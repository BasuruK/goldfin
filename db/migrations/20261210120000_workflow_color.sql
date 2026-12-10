-- +goose Up
-- NULL keeps the folder colour picked by its place in the list.
ALTER TABLE workflows ADD COLUMN color text CHECK (color IN ('blue', 'purple', 'orange'));

-- +goose Down
ALTER TABLE workflows DROP COLUMN color;
