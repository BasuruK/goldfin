-- The latest Probe of each saved Workflow (#294). Keeps the Document's name and size, never its bytes.

-- +goose Up
CREATE TABLE workflow_probes (
    workflow_id text PRIMARY KEY REFERENCES saved_workflows(id) ON DELETE CASCADE,
    workflow_name text NOT NULL,
    graph_nodes jsonb NOT NULL,
    results jsonb NOT NULL,
    document_name text NOT NULL,
    document_size bigint NOT NULL,
    duration_ms bigint NOT NULL,
    finished_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE workflow_probes;
