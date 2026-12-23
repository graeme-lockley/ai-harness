-- +goose Up
ALTER TABLE runs ADD COLUMN transcript TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE runs DROP COLUMN transcript;
