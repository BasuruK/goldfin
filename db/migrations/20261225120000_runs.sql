-- Unscored Runs over a Dataset (ADR 0017, ADR 0008). Document bytes stay in the blob store.
-- Down drops every Run and run_document row; finished results are not preserved on rollback.

-- +goose Up
CREATE TABLE runs (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    workflow_id text NOT NULL REFERENCES saved_workflows(id) ON DELETE CASCADE,
    workflow_name text NOT NULL CHECK (btrim(workflow_name) <> ''),
    dataset_name text NOT NULL CHECK (btrim(dataset_name) <> ''),
    definitions jsonb NOT NULL,
    state text NOT NULL CHECK (state IN ('running', 'completed', 'cancelled', 'interrupted')),
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    CHECK (
        (state = 'running' AND finished_at IS NULL)
        OR (state <> 'running' AND finished_at IS NOT NULL)
    )
);

CREATE UNIQUE INDEX runs_one_in_progress_per_workflow_idx ON runs (workflow_id) WHERE (state = 'running');

CREATE INDEX runs_workflow_id_idx ON runs (workflow_id);

CREATE TABLE run_documents (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    run_id text NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    position integer NOT NULL CHECK (position >= 0),
    document_id text NOT NULL,
    document_name text NOT NULL CHECK (btrim(document_name) <> ''),
    document_size bigint NOT NULL CHECK (document_size > 0),
    state text NOT NULL CHECK (state IN ('pending', 'running', 'completed', 'failed', 'cancelled')),
    results jsonb NOT NULL DEFAULT '[]'::jsonb,
    failure_reason text,
    duration_ms bigint,
    finished_at timestamptz,
    UNIQUE (run_id, position),
    UNIQUE (run_id, document_id)
);

-- +goose Down
DROP TABLE run_documents;
DROP TABLE runs;