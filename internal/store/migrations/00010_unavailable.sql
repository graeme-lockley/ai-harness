-- +goose Up
CREATE TABLE runs_new (
    id         TEXT PRIMARY KEY,
    card_id    TEXT NOT NULL REFERENCES cards (id),
    project_id TEXT NOT NULL REFERENCES projects (id),
    column_id  TEXT NOT NULL,
    step       TEXT NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('action', 'gate', 'publish', 'land')),
    attempt    INTEGER NOT NULL,
    started_at TEXT NOT NULL,
    ended_at   TEXT,
    outcome    TEXT CHECK (outcome IN ('ok', 'stuck', 'interrupted', 'unavailable')),
    exit_code  INTEGER,
    summary    TEXT NOT NULL DEFAULT '',
    log        TEXT NOT NULL,
    model      TEXT NOT NULL DEFAULT '',
    transcript TEXT NOT NULL DEFAULT ''
);
INSERT INTO runs_new (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, exit_code, summary, log, model, transcript)
    SELECT id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, exit_code, summary, log, model, transcript FROM runs;
DROP TABLE runs;
ALTER TABLE runs_new RENAME TO runs;
CREATE INDEX runs_card ON runs (card_id, started_at);

-- +goose Down
-- +goose StatementBegin
CREATE TEMP TABLE harness_downgrade_guard (reason TEXT);
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TEMP TRIGGER harness_downgrade_refuse BEFORE INSERT ON harness_downgrade_guard
BEGIN
    SELECT RAISE(ABORT, 'goose down from 10 would discard unavailable runs: export or delete them, then retry');
END;
-- +goose StatementEnd
INSERT INTO harness_downgrade_guard (reason) SELECT 'unavailable' FROM runs WHERE outcome = 'unavailable' LIMIT 1;
DROP TABLE harness_downgrade_guard;
CREATE TABLE runs_old (
    id         TEXT PRIMARY KEY,
    card_id    TEXT NOT NULL REFERENCES cards (id),
    project_id TEXT NOT NULL REFERENCES projects (id),
    column_id  TEXT NOT NULL,
    step       TEXT NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('action', 'gate', 'publish', 'land')),
    attempt    INTEGER NOT NULL,
    started_at TEXT NOT NULL,
    ended_at   TEXT,
    outcome    TEXT CHECK (outcome IN ('ok', 'stuck', 'interrupted')),
    exit_code  INTEGER,
    summary    TEXT NOT NULL DEFAULT '',
    log        TEXT NOT NULL,
    model      TEXT NOT NULL DEFAULT '',
    transcript TEXT NOT NULL DEFAULT ''
);
INSERT INTO runs_old (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, exit_code, summary, log, model, transcript)
    SELECT id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, exit_code, summary, log, model, transcript FROM runs;
DROP TABLE runs;
ALTER TABLE runs_old RENAME TO runs;
CREATE INDEX runs_card ON runs (card_id, started_at);
