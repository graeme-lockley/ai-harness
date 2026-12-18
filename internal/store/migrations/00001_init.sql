-- +goose Up
CREATE TABLE store_meta (
    id  INTEGER PRIMARY KEY CHECK (id = 1),
    seq INTEGER NOT NULL
);
INSERT INTO store_meta (id, seq) VALUES (1, 0);

CREATE TABLE projects (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    url        TEXT NOT NULL,
    position   INTEGER NOT NULL,
    state      TEXT NOT NULL CHECK (state IN ('serving')),
    created_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE projects;
DROP TABLE store_meta;
