-- Slice 3 pairing: factory provisioning + claim + pair handshake state.
--
-- factory_secret is stored plaintext (not hashed) because HMAC verification
-- on /v1/devices/pair needs the secret itself. The paired_at state machine
-- gates exposure: only useful for forging a single device's device_token in
-- the shipped-but-not-yet-paired window. See SECURITY.md §Provisioning.
ALTER TABLE devices ADD COLUMN factory_secret  TEXT;
ALTER TABLE devices ADD COLUMN pair_token_hash TEXT;
ALTER TABLE devices ADD COLUMN claimed_at      DATETIME;
ALTER TABLE devices ADD COLUMN paired_at       DATETIME;
ALTER TABLE devices ADD COLUMN last_pair_ts    INTEGER;
