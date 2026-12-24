-- Datasets and their Documents (ADR 0017). The Document bytes are in the blob store, not here.

-- +goose Up
CREATE TABLE datasets (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    name text NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE dataset_documents (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    dataset_id text NOT NULL REFERENCES datasets(id) ON DELETE RESTRICT,
    name text NOT NULL CHECK (btrim(name) <> ''),
    media_type text NOT NULL,
    size bigint NOT NULL CHECK (size > 0),
    uploaded_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX dataset_documents_dataset_id_idx ON dataset_documents (dataset_id);

-- +goose Down
DROP TABLE dataset_documents;
DROP TABLE datasets;
