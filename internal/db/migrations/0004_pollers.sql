-- Custom SNMP pollers defined as data (Phase 1a).
CREATE TABLE pollers (
    id               BIGSERIAL PRIMARY KEY,
    tenant_id        BIGINT REFERENCES tenants(id) ON DELETE CASCADE, -- NULL = GNC-wide
    key              TEXT NOT NULL UNIQUE CHECK (key ~ '^[a-z0-9][a-z0-9_.-]{0,63}$'),
    name             TEXT NOT NULL CHECK (name <> ''),
    kind             TEXT NOT NULL CHECK (kind IN ('scalar', 'table')),
    definition       JSONB NOT NULL DEFAULT '{}',
    scope            JSONB NOT NULL DEFAULT '{}',
    interval_seconds INT NOT NULL CHECK (interval_seconds BETWEEN 60 AND 86400),
    enabled          BOOLEAN NOT NULL DEFAULT true,
    builtin          BOOLEAN NOT NULL DEFAULT false,
    pack_version     INT NOT NULL DEFAULT 0,
    created_by       BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_by       BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Latest values of every field, one row per (device, poller, SNMP index).
CREATE TABLE poller_rows (
    device_id  BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    poller_id  BIGINT NOT NULL REFERENCES pollers(id) ON DELETE CASCADE,
    idx        TEXT NOT NULL,
    tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    data       JSONB NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (device_id, poller_id, idx)
);
CREATE INDEX poller_rows_poller_idx ON poller_rows(poller_id);

-- Result of the last run per (device, poller).
CREATE TABLE poller_state (
    device_id   BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    poller_id   BIGINT NOT NULL REFERENCES pollers(id) ON DELETE CASCADE,
    last_run_at TIMESTAMPTZ NOT NULL,
    last_ok_at  TIMESTAMPTZ,
    last_error  TEXT NOT NULL DEFAULT '',
    duration_ms INT NOT NULL DEFAULT 0,
    rows        INT NOT NULL DEFAULT 0,
    limited     BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (device_id, poller_id)
);
CREATE INDEX poller_state_poller_idx ON poller_state(poller_id);

-- Uploaded MIB modules (parsed only, never executed).
CREATE TABLE mibs (
    id          BIGSERIAL PRIMARY KEY,
    module      TEXT NOT NULL UNIQUE,
    filename    TEXT NOT NULL,
    source      TEXT NOT NULL CHECK (octet_length(source) <= 2097152),
    uploaded_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    uploaded_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
