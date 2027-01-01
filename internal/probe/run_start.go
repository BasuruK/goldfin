package probe

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
)

const (
	refusedNoDatasetNode refusal = "A Run needs a Workflow that starts from a Dataset node. Add one to its graph, then save."
	refusedEmptyDataset  refusal = "This Workflow's Dataset has no Documents. Add one, then start the Run."
	refusedUnreadNode    refusal = "Goldfin could not read a Connector or its Credential, so the Run did not start."
	refusedUnconfirmed   refusal = "Goldfin could not confirm that the Run was saved, so it will not execute. Try again."
)

// runStart is a Run ready to be saved. Its graph, Connectors and definitions come from one read of the Workflow,
// so an edit made meanwhile reaches neither the saved copy nor the execution.
type runStart struct {
	workflowID  string
	datasetID   string
	graph       workflow.Graph // Named after the saved Workflow.
	resolved    map[string]nodeResolution
	definitions []byte
}

// startedRun has the keys that the list of a Workflow's Runs uses.
type startedRun struct {
	ID          string    `json:"id"`
	DatasetName string    `json:"datasetName"`
	State       string    `json:"state"`
	StartedAt   time.Time `json:"startedAt"`
}

// prepareRun reads all that a Run executes with. It holds no lock, because it makes several queries per node.
func (h *workflowHandler) prepareRun(ctx context.Context, workflowID string) (runStart, error) {
	ctx, cancel := context.WithTimeout(ctx, workflowResolveBudget)
	defer cancel()
	wf, err := h.loadWorkflow(ctx, workflowID, true)
	if err != nil {
		return runStart{}, err
	}
	source := slices.IndexFunc(wf.Nodes, func(n workflow.Node) bool { return n.Operation == workflow.Dataset })
	if source < 0 {
		return runStart{}, refusedNoDatasetNode
	}
	datasetID := wf.Nodes[source].DatasetID
	if datasetID == "" {
		return runStart{}, refusedNoDataset
	}
	resolved, err := h.resolveWorkflow(ctx, wf.Nodes)
	if err != nil {
		return runStart{}, err
	}
	// Before refuseUnresolved, whose reason quotes a node's name.
	definitions, err := snapshotDefinitions(wf.Nodes, resolved)
	if err != nil {
		return runStart{}, err
	}
	if err := refuseUnresolved(wf.Nodes, resolved); err != nil {
		return runStart{}, err
	}
	if namesCredential(wf.Name, resolved) {
		return runStart{}, refusedCredentialText
	}
	return runStart{workflowID: workflowID, datasetID: datasetID, graph: workflow.Graph{Name: wf.Name, Nodes: wf.Nodes},
		resolved: resolved, definitions: definitions}, nil
}

// refuseUnresolved refuses a graph with a node that would fail on every Document. That node's Credential is unknown too,
// so the definitions could not be checked for it.
func refuseUnresolved(nodes []workflow.Node, resolved map[string]nodeResolution) error {
	for _, node := range nodes {
		res := resolved[strings.TrimSpace(node.ID)]
		if node.Operation != "" || res.ocr != nil || res.llm != nil {
			continue
		}
		why := res.err
		switch {
		case why == nil, isInvalidConnectorID(why):
			why = errWrongConnector // The Connector is gone.
		case errors.Is(why, errDisabledModel), errors.Is(why, errWrongConnector), errors.Is(why, errUnknownPrompt):
		default:
			return refusedUnreadNode
		}
		// An OCR node gives the same words for these errors.
		return refusal(strings.TrimSpace(node.Name) + ": " + workflowNodeLLMError(why))
	}
	return nil
}

// namesCredential checks a name that a Run keeps outside its definitions: its Workflow's, its Dataset's or a Document's.
func namesCredential(name string, resolved map[string]nodeResolution) bool {
	for _, res := range resolved {
		_, _, credential, _ := defineConnector(res) // snapshotDefinitions has already returned its error.
		if strings.TrimSpace(credential) != "" && mayContainAny(name, []string{credential}) {
			return true
		}
	}
	return false
}

// saveRun saves the Run with its Documents, all in one transaction. With refusedUnconfirmed the Run may be saved all the
// same: pass the returned ID to closeUnconfirmedRun.
func (h *workflowHandler) saveRun(ctx context.Context, start runStart) (startedRun, error) {
	// A browser that closes must not cut the commit off.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), workflowSaveBudget)
	defer cancel()
	run := startedRun{State: "running"}
	committing := false
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		// The deletes lock the same rows, so none can slip between this transaction's reads and its commit.
		err := tx.QueryRow(ctx, `SELECT id FROM saved_workflows WHERE id=$1 FOR KEY SHARE`, start.workflowID).Scan(new(string))
		if err != nil {
			return noRowsAs(err, errWorkflowMissing)
		}
		// The graph may have moved to another Dataset since it was read, and this one may be deleted.
		err = tx.QueryRow(ctx, `SELECT name FROM datasets WHERE id=$1 FOR SHARE`, start.datasetID).Scan(&run.DatasetName)
		if err != nil {
			return noRowsAs(err, refusedNoDataset)
		}
		err = tx.QueryRow(ctx, `INSERT INTO runs (workflow_id, workflow_name, dataset_name, definitions, state)
 VALUES ($1, $2, $3, $4, $5) RETURNING id, started_at`,
			start.workflowID, start.graph.Name, run.DatasetName, start.definitions, run.State).Scan(&run.ID, &run.StartedAt)
		if sqlstateOf(err) == "23505" { // runs_one_in_progress_per_workflow_idx
			return refusal("A Run is in progress on Workflow " + start.graph.Name + ".")
		}
		if err != nil {
			return err
		}
		// A new statement, so it sees what a delete that held the Dataset's lock has committed.
		names, err := saveRunDocuments(ctx, tx, run.ID, start.datasetID)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(append(names, run.DatasetName), func(name string) bool { return namesCredential(name, start.resolved) }) {
			return refusedCredentialText
		}
		committing = true
		return nil
	})
	if err != nil && committing {
		err = refusedUnconfirmed
	}
	run.StartedAt = run.StartedAt.UTC()
	return run, err
}

// saveRunDocuments copies the Dataset's Documents into the Run, in the Dataset's own order, and returns their names.
func saveRunDocuments(ctx context.Context, tx pgx.Tx, runID, datasetID string) ([]string, error) {
	rows, _ := tx.Query(ctx, `INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
 SELECT $1, row_number() OVER (ORDER BY uploaded_at, id) - 1, id, name, size, 'pending' FROM dataset_documents WHERE dataset_id=$2
 RETURNING document_name`, runID, datasetID) // CollectRows returns its error.
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err == nil && len(names) == 0 {
		err = refusedEmptyDataset
	}
	return names, err
}

func noRowsAs(err, missing error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return missing
	}
	return err
}

// closeUnconfirmedRun closes a Run whose commit gave no answer. Postgres may have saved it or may still do so, and with
// nothing executing it, it would block its Workflow until a restart.
func (r *runner) closeUnconfirmedRun(ctx context.Context, workflowID, runID string) {
	r.untilDone(ctx, runID, func(ctx context.Context) error {
		// saveRun's transaction shares this lock, so this waits until Postgres has ended it either way.
		if _, err := r.pool.Exec(ctx, `SELECT FROM saved_workflows WHERE id=$1 FOR UPDATE`, workflowID); err != nil {
			return err
		}
		return r.interruptRun(ctx, runID)
	})
}
