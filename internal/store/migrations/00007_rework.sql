-- +goose Up
CREATE TABLE card_events_new (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    card_id TEXT NOT NULL REFERENCES cards (id),
    seq     INTEGER NOT NULL,
    kind    TEXT NOT NULL CHECK (kind IN ('created', 'content', 'transition', 'answer', 'reorder', 'run', 'failed', 'restart', 'rework')),
    at      TEXT NOT NULL,
    detail  TEXT NOT NULL
);
INSERT INTO card_events_new (id, card_id, seq, kind, at, detail)
    SELECT id, card_id, seq, kind, at, detail FROM card_events;
DROP TABLE card_events;
ALTER TABLE card_events_new RENAME TO card_events;
CREATE INDEX card_events_card ON card_events (card_id, id);

-- +goose Down
-- +goose StatementBegin
CREATE TEMP TABLE harness_downgrade_guard (reason TEXT);
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TEMP TRIGGER harness_downgrade_refuse BEFORE INSERT ON harness_downgrade_guard
BEGIN
    SELECT RAISE(ABORT, 'goose down from 7 would delete rework card_events rows: export or delete them, then retry');
END;
-- +goose StatementEnd
INSERT INTO harness_downgrade_guard (reason) SELECT 'rework' FROM card_events WHERE kind = 'rework' LIMIT 1;
DROP TABLE harness_downgrade_guard;
CREATE TABLE card_events_old (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    card_id TEXT NOT NULL REFERENCES cards (id),
    seq     INTEGER NOT NULL,
    kind    TEXT NOT NULL CHECK (kind IN ('created', 'content', 'transition', 'answer', 'reorder', 'run', 'failed', 'restart')),
    at      TEXT NOT NULL,
    detail  TEXT NOT NULL
);
INSERT INTO card_events_old (id, card_id, seq, kind, at, detail)
    SELECT id, card_id, seq, kind, at, detail FROM card_events
    WHERE kind IN ('created', 'content', 'transition', 'answer', 'reorder', 'run', 'failed', 'restart');
DROP TABLE card_events;
ALTER TABLE card_events_old RENAME TO card_events;
CREATE INDEX card_events_card ON card_events (card_id, id);
