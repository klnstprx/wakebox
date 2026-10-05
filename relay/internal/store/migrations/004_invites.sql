CREATE TABLE invites (
    secret_hash TEXT PRIMARY KEY,
    created_at DATETIME NOT NULL,
    expires_at DATETIME NOT NULL,
    reserved_enrollment_id TEXT UNIQUE REFERENCES enrollments(id) ON DELETE SET NULL,
    used_at DATETIME,
    revoked_at DATETIME
);
CREATE TABLE contact_attempts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    client_ip TEXT NOT NULL,
    created_at DATETIME NOT NULL
);
CREATE INDEX contact_attempts_time ON contact_attempts(created_at);
