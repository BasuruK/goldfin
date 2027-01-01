package probe

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	refusedUnread refusal = "Could not read this Document from storage."
	// The Probe's wording asks the operator to choose another Document, which a Run cannot do.
	refusedUnsuitedRun refusal = "This Document's type does not suit the Workflow. Use DOCX only with OCR, and UTF-8 text only with LLMs."
)

var (
	// errRunDocumentNotSaved must stop the whole Run, which would otherwise pay for results it loses.
	errRunDocumentNotSaved = errors.New("could not save a Document of a Run")
	// errRunDocumentNotHeld ends this Document only: it was not pending, its Run was not running, or it was cancelled or deleted since.
	errRunDocumentNotHeld = errors.New("a Document of a Run is no longer held")
	// errRunDocumentStopped means ctx ended first: the row stays pending, or running with its finished nodes, for the caller to close.
	errRunDocumentStopped = errors.New("a Document of a Run was stopped")
)

// executeRunDocument executes one pending run_documents row with Connectors resolved when its Run started, and
// saves the results after each node. A failed Document returns nil: the row says how it ended.
func (h *workflowHandler) executeRunDocument(ctx context.Context, graph workflow.Graph, resolved map[string]nodeResolution, rowID string) error {
	if ctx.Err() != nil {
		return errRunDocumentStopped
	}
	started := time.Now()
	// This locks the Run, then the Document. Any transaction that changes both must use that order, or it can deadlock.
	documentID, err := h.writeRunDocument(ctx, `UPDATE run_documents SET state='running'
 WHERE id=$1 AND state='pending'
 AND EXISTS (SELECT FROM runs WHERE id=run_documents.run_id AND state='running' FOR SHARE) RETURNING document_id`, rowID)
	if err != nil {
		return err
	}
	run := *h // The handler is shared with Probes, which never retry.
	run.rateLimits = runRateLimits(graph)
	results, err := run.executeStoredDocument(ctx, graph, resolved, documentID, func(done []workflowNodeProbe) error {
		// A stopped call surfaces as a failed node, but that node did not finish.
		if ctx.Err() != nil && done[len(done)-1].Status == "failed" {
			return errRunDocumentStopped
		}
		kept := slices.Clone(done)
		clearHiddenWorkflowOutputs(kept, graph.Nodes, true)
		for i := range kept {
			// Postgres refuses NUL in jsonb, which would stop the whole Run.
			kept[i].Error = strings.ReplaceAll(kept[i].Error, "\x00", "\uFFFD") // A TOON error can quote the answer.
			kept[i].Text = strings.ReplaceAll(kept[i].Text, "\x00", "\uFFFD")
			kept[i].StopReason = strings.ReplaceAll(kept[i].StopReason, "\x00", "\uFFFD")
		}
		_, err := h.writeRunDocument(ctx, `UPDATE run_documents SET results=$2
 WHERE id=$1 AND state='running' RETURNING document_id`, rowID, kept)
		return err
	})
	switch {
	case errors.Is(err, errRunDocumentNotSaved), errors.Is(err, errRunDocumentNotHeld):
		return err
	case err != nil && ctx.Err() != nil:
		return errRunDocumentStopped
	}
	state, reason := describeEnding(results, err)
	finished := time.Now()
	_, err = h.writeRunDocument(ctx, `UPDATE run_documents
 SET state=$2, failure_reason=NULLIF($3, ''), duration_ms=$4, finished_at=$5
 WHERE id=$1 AND state='running' RETURNING document_id`,
		rowID, state, reason, finished.Sub(started).Milliseconds(), finished)
	return err
}

func (h *workflowHandler) executeStoredDocument(ctx context.Context, graph workflow.Graph, resolved map[string]nodeResolution, documentID string, afterNode func([]workflowNodeProbe) error) ([]workflowNodeProbe, error) {
	doc, err := h.chooseDocument(ctx, graph.Nodes, probeDocument{storedID: documentID})
	if err != nil {
		if !errors.As(err, new(refusal)) {
			err = refusedUnread
		}
		return nil, err
	}
	return h.executeDocument(ctx, graph, resolved, doc.data, doc.mimeType, afterNode)
}

// describeEnding returns the failure reason too. A cut-off answer is not a failure (ADR 0003).
func describeEnding(results []workflowNodeProbe, err error) (state, reason string) {
	if err != nil {
		var known refusal
		switch {
		case !errors.As(err, &known):
			known = "This Workflow's graph cannot be executed."
		case known == refusedUnsuitedType:
			known = refusedUnsuitedRun
		}
		return "failed", string(known)
	}
	failed := slices.IndexFunc(results, func(node workflowNodeProbe) bool { return node.Status == "failed" })
	if failed < 0 {
		return "completed", ""
	}
	node := results[failed]
	// Later lines can quote the provider's answer, which stays in the node's own result.
	why, _, _ := strings.Cut(node.Error, "\n")
	return "failed", node.NodeName + ": " + why
}

// writeRunDocument runs an UPDATE that names the state it expects and returns document_id.
func (h *workflowHandler) writeRunDocument(ctx context.Context, sql string, args ...any) (string, error) {
	// A stop must not lose a finished node. The expected state still protects a cancelled row.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), workflowSaveBudget)
	defer cancel()
	var documentID string
	err := h.pool.QueryRow(ctx, sql, args...).Scan(&documentID)
	if err == nil {
		return documentID, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errRunDocumentNotHeld
	}
	// Only the SQLSTATE: the error text can quote extracted text.
	var pgErr *pgconn.PgError
	sqlstate := ""
	if errors.As(err, &pgErr) {
		sqlstate = pgErr.Code
	}
	return "", fmt.Errorf("%w (sqlstate %q, timed out %t)", errRunDocumentNotSaved, sqlstate, errors.Is(err, context.DeadlineExceeded))
}
