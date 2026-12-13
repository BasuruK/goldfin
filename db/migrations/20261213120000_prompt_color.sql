-- +goose Up
ALTER TABLE prompts ADD COLUMN color text CHECK (color ~ '^#[0-9a-f]{6}$');

-- +goose Down
ALTER TABLE prompts DROP COLUMN color;
