CREATE TABLE intents (
    id TEXT PRIMARY KEY,
    manifest TEXT NOT NULL,
    attempted REAL,
    token TEXT NOT NULL,
    confirmed INTEGER NOT NULL CHECK (confirmed IN (0, 1))
);
