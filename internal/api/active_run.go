package api

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// activeRunError is returned when a delete would disturb a Run still in progress.
type activeRunError struct {
	WorkflowName string
}

func (e *activeRunError) Error() string {
	return "active Run on Workflow " + e.WorkflowName
}

func activeRunMessage(workflowName string) string {
	return "A Run is in progress on Workflow " + workflowName + "."
}

// Starting a Run must lock the saved_workflows row, then the datasets row, before reading the Documents:
// run_documents.document_id has no foreign key.

type activeRunQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func activeRunUsingDocument(ctx context.Context, q activeRunQuerier, documentID string) (string, error) {
	var name string
	err := q.QueryRow(ctx, `
		SELECT w.name
		FROM runs r
		JOIN saved_workflows w ON w.id = r.workflow_id
		JOIN run_documents rd ON rd.run_id = r.id
		WHERE r.state = 'running' AND rd.document_id = $1
		ORDER BY w.name
		LIMIT 1`, documentID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

func activeRunUsingDataset(ctx context.Context, q activeRunQuerier, datasetID string) (string, error) {
	var name string
	err := q.QueryRow(ctx, `
		SELECT w.name
		FROM runs r
		JOIN saved_workflows w ON w.id = r.workflow_id
		JOIN run_documents rd ON rd.run_id = r.id
		JOIN dataset_documents dd ON dd.id = rd.document_id
		WHERE r.state = 'running' AND dd.dataset_id = $1
		ORDER BY w.name
		LIMIT 1`, datasetID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

func activeRunUsingSavedWorkflow(ctx context.Context, q activeRunQuerier, savedWorkflowID string) (string, error) {
	var name string
	err := q.QueryRow(ctx, `
		SELECT w.name
		FROM runs r
		JOIN saved_workflows w ON w.id = r.workflow_id
		WHERE r.state = 'running' AND r.workflow_id = $1
		LIMIT 1`, savedWorkflowID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

func refuseActiveRun(name string) error {
	if name == "" {
		return nil
	}
	return &activeRunError{WorkflowName: name}
}
