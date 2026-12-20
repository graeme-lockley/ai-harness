-- +goose Up
CREATE TABLE cards (
    id         TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects (id),
    board      TEXT NOT NULL,
    template   TEXT NOT NULL,
    title      TEXT NOT NULL,
    priority   TEXT NOT NULL CHECK (priority IN ('high', 'normal')),
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL,
    fields     TEXT NOT NULL,
    facts      TEXT NOT NULL DEFAULT '{}',
    body       TEXT NOT NULL,
    column_id  TEXT NOT NULL,
    sub_column TEXT CHECK (sub_column IN ('ready', 'doing', 'done', 'published')),
    rank       INTEGER NOT NULL,
    revision   INTEGER NOT NULL,
    CHECK ((column_id IN ('draft', 'closed', 'stranded')) = (sub_column IS NULL))
);
CREATE INDEX cards_position ON cards (project_id, board, column_id, sub_column, rank);

CREATE TABLE card_events (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    card_id TEXT NOT NULL REFERENCES cards (id),
    seq     INTEGER NOT NULL,
    kind    TEXT NOT NULL CHECK (kind IN ('created', 'content', 'transition')),
    at      TEXT NOT NULL,
    detail  TEXT NOT NULL
);
CREATE INDEX card_events_card ON card_events (card_id, id);

-- +goose Down
DROP TABLE card_events;
DROP TABLE cards;
