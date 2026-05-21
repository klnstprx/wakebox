CREATE TABLE devices (
    id                  TEXT PRIMARY KEY,
    device_token_hash   TEXT NOT NULL UNIQUE,
    label               TEXT,
    created_at          DATETIME NOT NULL,
    last_seen           DATETIME
);

CREATE TABLE bookmarks (
    secret_hash         TEXT PRIMARY KEY,
    device_id           TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    label               TEXT,
    created_at          DATETIME NOT NULL,
    last_used_at        DATETIME
);

CREATE TABLE targets (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id           TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    label               TEXT NOT NULL,
    mac                 TEXT NOT NULL,
    created_at          DATETIME NOT NULL,
    UNIQUE(device_id, mac)
);

-- Covers ListTargetsByDevice's WHERE device_id = ? ORDER BY id without a sort.
CREATE INDEX targets_by_device ON targets(device_id, id);
