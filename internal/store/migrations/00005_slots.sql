-- +goose Up
ALTER TABLE cards ADD COLUMN slot INTEGER;
CREATE UNIQUE INDEX cards_slot ON cards (slot) WHERE slot IS NOT NULL;
ALTER TABLE runs ADD COLUMN model TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE runs DROP COLUMN model;
DROP INDEX cards_slot;
ALTER TABLE cards DROP COLUMN slot;
