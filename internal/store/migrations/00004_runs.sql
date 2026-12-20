-- +goose Up
ALTER TABLE cards ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE cards ADD COLUMN failed INTEGER NOT NULL DEFAULT 0 CHECK (failed IN (0, 1));
ALTER TABLE cards ADD COLUMN run_id TEXT;

CREATE TABLE workspaces (
    project_id TEXT NOT NULL REFERENCES projects (id),
    name       TEXT NOT NULL,
    dir        TEXT NOT NULL,
    card_id    TEXT UNIQUE REFERENCES cards (id),
    freshen    INTEGER NOT NULL DEFAULT 0 CHECK (freshen IN (0, 1)),
    PRIMARY KEY (project_id, name)
);

CREATE TABLE runs (
    id         TEXT PRIMARY KEY,
    card_id    TEXT NOT NULL REFERENCES cards (id),
    project_id TEXT NOT NULL REFERENCES projects (id),
    column_id  TEXT NOT NULL,
    step       TEXT NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('action', 'gate', 'publish')),
    attempt    INTEGER NOT NULL,
    started_at TEXT NOT NULL,
    ended_at   TEXT,
    outcome    TEXT CHECK (outcome IN ('ok', 'stuck', 'interrupted')),
    exit_code  INTEGER,
    summary    TEXT NOT NULL DEFAULT '',
    log        TEXT NOT NULL
);
CREATE INDEX runs_card ON runs (card_id, started_at);

CREATE TABLE card_events_new (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    card_id TEXT NOT NULL REFERENCES cards (id),
    seq     INTEGER NOT NULL,
    kind    TEXT NOT NULL CHECK (kind IN ('created', 'content', 'transition', 'answer', 'reorder', 'run', 'failed', 'restart')),
    at      TEXT NOT NULL,
    detail  TEXT NOT NULL
);
INSERT INTO card_events_new (id, card_id, seq, kind, at, detail)
    SELECT id, card_id, seq, kind, at, detail FROM card_events;
DROP TABLE card_events;
ALTER TABLE card_events_new RENAME TO card_events;
CREATE INDEX card_events_card ON card_events (card_id, id);

-- +goose Down
CREATE TABLE card_events_old (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    card_id TEXT NOT NULL REFERENCES cards (id),
    seq     INTEGER NOT NULL,
    kind    TEXT NOT NULL CHECK (kind IN ('created', 'content', 'transition', 'answer', 'reorder')),
    at      TEXT NOT NULL,
    detail  TEXT NOT NULL
);
INSERT INTO card_events_old (id, card_id, seq, kind, at, detail)
    SELECT id, card_id, seq, kind, at, detail FROM card_events
    WHERE kind IN ('created', 'content', 'transition', 'answer', 'reorder');
DROP TABLE card_events;
ALTER TABLE card_events_old RENAME TO card_events;
CREATE INDEX card_events_card ON card_events (card_id, id);
DROP TABLE runs;
DROP TABLE workspaces;
ALTER TABLE cards DROP COLUMN run_id;
ALTER TABLE cards DROP COLUMN failed;
ALTER TABLE cards DROP COLUMN attempts;
