-- +goose Up
-- The folder colour an operator picked, as lowercase #rrggbb; NULL keeps the colour of its place in the list.
ALTER TABLE workflows ADD COLUMN color text CHECK (color ~ '^#[0-9a-f]{6}$');

-- +goose Down
ALTER TABLE workflows DROP COLUMN color;
