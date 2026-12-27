-- +goose Up
ALTER TABLE cards ADD COLUMN parent_id TEXT REFERENCES cards (id) ON DELETE SET NULL;
CREATE INDEX cards_parent ON cards (parent_id);

-- +goose Down
-- +goose StatementBegin
CREATE TEMP TABLE harness_downgrade_guard (reason TEXT);
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TEMP TRIGGER harness_downgrade_refuse BEFORE INSERT ON harness_downgrade_guard
BEGIN
    SELECT RAISE(ABORT, 'goose down from 11 would discard parent links: clear them, then retry');
END;
-- +goose StatementEnd
INSERT INTO harness_downgrade_guard (reason) SELECT 'parent' FROM cards WHERE parent_id IS NOT NULL LIMIT 1;
DROP TABLE harness_downgrade_guard;
DROP INDEX cards_parent;
ALTER TABLE cards DROP COLUMN parent_id;
