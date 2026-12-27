-- +goose Up
CREATE TABLE board_state (
    project_id TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    board TEXT NOT NULL,
    frozen INTEGER NOT NULL CHECK (frozen IN (0, 1)),
    PRIMARY KEY (project_id, board)
);
CREATE TABLE board_state_seeded (
    id INTEGER PRIMARY KEY CHECK (id = 1)
);

-- +goose Down
-- +goose StatementBegin
CREATE TEMP TABLE harness_downgrade_guard (reason TEXT);
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TEMP TRIGGER harness_downgrade_refuse BEFORE INSERT ON harness_downgrade_guard
BEGIN
    SELECT RAISE(ABORT, 'goose down from 12 would discard frozen boards: resume every frozen board, then retry');
END;
-- +goose StatementEnd
INSERT INTO harness_downgrade_guard (reason) SELECT 'frozen' FROM board_state WHERE frozen = 1 LIMIT 1;
DROP TABLE harness_downgrade_guard;
DROP TABLE board_state_seeded;
DROP TABLE board_state;
