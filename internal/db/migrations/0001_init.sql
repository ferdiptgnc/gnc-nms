CREATE TABLE tenants (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL UNIQUE,
    down_after  INT  NOT NULL DEFAULT 3 CHECK (down_after BETWEEN 1 AND 20),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE users (
    id            BIGSERIAL PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE,
    name          TEXT NOT NULL DEFAULT '',
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL CHECK (role IN ('platform_admin','noc','tenant_admin','tenant_viewer')),
    tenant_id     BIGINT REFERENCES tenants(id) ON DELETE CASCADE,
    locale        TEXT NOT NULL DEFAULT 'id',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((role IN ('tenant_admin','tenant_viewer')) = (tenant_id IS NOT NULL))
);

CREATE TABLE user_tenants (
    user_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, tenant_id)
);

CREATE TABLE sessions (
    token_hash BYTEA PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE api_tokens (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    token_hash   BYTEA NOT NULL UNIQUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ
);

CREATE TABLE snmp_credentials (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    version    TEXT NOT NULL CHECK (version IN ('1','2c','3')),
    secret_enc TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE devices (
    id                 BIGSERIAL PRIMARY KEY,
    tenant_id          BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    hostname           TEXT NOT NULL,
    ip                 TEXT NOT NULL,
    snmp_credential_id BIGINT REFERENCES snmp_credentials(id) ON DELETE SET NULL,
    parent_id          BIGINT REFERENCES devices(id) ON DELETE SET NULL,
    vendor             TEXT NOT NULL DEFAULT '',
    os                 TEXT NOT NULL DEFAULT '',
    model              TEXT NOT NULL DEFAULT '',
    version            TEXT NOT NULL DEFAULT '',
    serial             TEXT NOT NULL DEFAULT '',
    sys_name           TEXT NOT NULL DEFAULT '',
    sys_descr          TEXT NOT NULL DEFAULT '',
    sys_object_id      TEXT NOT NULL DEFAULT '',
    location           TEXT NOT NULL DEFAULT '',
    status             TEXT NOT NULL DEFAULT 'unknown',
    status_reason      TEXT NOT NULL DEFAULT '',
    status_state       JSONB NOT NULL DEFAULT '{}',
    last_polled_at     TIMESTAMPTZ,
    last_poll_ms       INT NOT NULL DEFAULT 0,
    uptime_s           BIGINT NOT NULL DEFAULT 0,
    icmp_rtt_ms        DOUBLE PRECISION NOT NULL DEFAULT 0,
    icmp_loss          DOUBLE PRECISION NOT NULL DEFAULT 0,
    disabled           BOOLEAN NOT NULL DEFAULT false,
    tags               TEXT[] NOT NULL DEFAULT '{}',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, ip)
);
CREATE INDEX devices_tenant_idx ON devices(tenant_id);

CREATE TABLE ports (
    id             BIGSERIAL PRIMARY KEY,
    tenant_id      BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id      BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    if_index       INT NOT NULL,
    name           TEXT NOT NULL DEFAULT '',
    alias          TEXT NOT NULL DEFAULT '',
    descr          TEXT NOT NULL DEFAULT '',
    type           INT NOT NULL DEFAULT 0,
    speed_bps      BIGINT NOT NULL DEFAULT 0,
    admin_status   INT NOT NULL DEFAULT 0,
    oper_status    INT NOT NULL DEFAULT 0,
    mac            TEXT NOT NULL DEFAULT '',
    in_bps         DOUBLE PRECISION NOT NULL DEFAULT 0,
    out_bps        DOUBLE PRECISION NOT NULL DEFAULT 0,
    last_change_at TIMESTAMPTZ,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (device_id, if_index)
);

CREATE TABLE sensors (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id  BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,
    idx        TEXT NOT NULL,
    descr      TEXT NOT NULL DEFAULT '',
    unit       TEXT NOT NULL DEFAULT '',
    value      DOUBLE PRECISION NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (device_id, kind, idx)
);

CREATE TABLE events (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id  BIGINT REFERENCES devices(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL,
    message    TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX events_tenant_time_idx ON events(tenant_id, created_at DESC);

CREATE TABLE alert_rules (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    kind       TEXT NOT NULL,
    params     JSONB NOT NULL DEFAULT '{}',
    severity   TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('info','warning','critical')),
    scope      JSONB NOT NULL DEFAULT '{}',
    enabled    BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE alerts (
    id               BIGSERIAL PRIMARY KEY,
    tenant_id        BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    rule_id          BIGINT REFERENCES alert_rules(id) ON DELETE SET NULL,
    device_id        BIGINT REFERENCES devices(id) ON DELETE CASCADE,
    port_id          BIGINT REFERENCES ports(id) ON DELETE SET NULL,
    subject          TEXT NOT NULL,
    state            TEXT NOT NULL CHECK (state IN ('firing','acknowledged','resolved')),
    severity         TEXT NOT NULL,
    title            TEXT NOT NULL,
    details          TEXT NOT NULL DEFAULT '',
    started_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    acked_by         BIGINT REFERENCES users(id) ON DELETE SET NULL,
    acked_at         TIMESTAMPTZ,
    resolved_at      TIMESTAMPTZ,
    last_notified_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX alerts_open_unique ON alerts(rule_id, subject) WHERE state <> 'resolved';
CREATE INDEX alerts_tenant_idx ON alerts(tenant_id, started_at DESC);

CREATE TABLE notification_channels (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('telegram','whatsapp_cloud','whatsapp_gateway','email','webhook')),
    name       TEXT NOT NULL,
    config_enc TEXT NOT NULL,
    enabled    BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE discovery_jobs (
    id             BIGSERIAL PRIMARY KEY,
    tenant_id      BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    cidr           TEXT NOT NULL,
    credential_ids BIGINT[] NOT NULL DEFAULT '{}',
    status         TEXT NOT NULL DEFAULT 'pending',
    found          INT NOT NULL DEFAULT 0,
    error          TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at    TIMESTAMPTZ
);

CREATE TABLE audit_log (
    id         BIGSERIAL PRIMARY KEY,
    user_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    tenant_id  BIGINT REFERENCES tenants(id) ON DELETE CASCADE,
    action     TEXT NOT NULL,
    target     TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
