-- Self-service enrollment credentials. Existing rows remain present as
-- credential_version=1 but cannot authenticate through the v2 middleware.
ALTER TABLE devices ADD COLUMN credential_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE devices ADD COLUMN recovery_secret_hash TEXT;

CREATE UNIQUE INDEX devices_recovery_secret_hash
    ON devices(recovery_secret_hash)
    WHERE recovery_secret_hash IS NOT NULL;

CREATE TABLE enrollments (
    id                        TEXT PRIMARY KEY,
    purpose                   TEXT NOT NULL CHECK (purpose IN ('register', 'recover')),
    owner_secret_hash         TEXT NOT NULL,
    setup_secret_hash         TEXT NOT NULL,
    created_ip                TEXT NOT NULL,
    created_at                DATETIME NOT NULL,
    expires_at                DATETIME NOT NULL,
    state                     TEXT NOT NULL CHECK (state IN ('pending', 'completed')),
    device_id                 TEXT REFERENCES devices(id),
    polling_token_hash        TEXT,
    recovery_secret_hash      TEXT,
    completed_at              DATETIME,
    receipt_expires_at        DATETIME,
    UNIQUE(owner_secret_hash, setup_secret_hash, purpose)
);

CREATE INDEX enrollments_state_expiry ON enrollments(state, expires_at);
CREATE INDEX enrollments_receipt_expiry ON enrollments(state, receipt_expires_at);

CREATE TABLE enrollment_creation_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    client_ip   TEXT NOT NULL,
    created_at  DATETIME NOT NULL
);

CREATE INDEX enrollment_creation_events_ip_time
    ON enrollment_creation_events(client_ip, created_at);
