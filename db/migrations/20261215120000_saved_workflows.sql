-- +goose Up
-- The existing workflows table owns Node Graphs (ADR 0015).
CREATE TABLE saved_workflows (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    name text NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
    graph_id text NOT NULL REFERENCES workflows(id) ON DELETE RESTRICT,
    color text CHECK (color ~ '^#[0-9a-f]{6}$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX saved_workflows_graph_id_idx ON saved_workflows (graph_id);

-- +goose Down
DROP TABLE saved_workflows;
