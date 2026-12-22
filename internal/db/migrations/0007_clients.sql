CREATE TABLE api_credentials (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    kind       TEXT NOT NULL DEFAULT 'routeros' CHECK (kind IN ('routeros')),
    secret_enc TEXT NOT NULL,
    port       INT  NOT NULL DEFAULT 8729 CHECK (port BETWEEN 1 AND 65535),
    tls_mode   TEXT NOT NULL DEFAULT 'tls_pinned' CHECK (tls_mode IN ('tls_pinned','plain')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE devices
    ADD COLUMN api_credential_id BIGINT REFERENCES api_credentials(id) ON DELETE SET NULL,
    ADD COLUMN api_cert_sha256   TEXT NOT NULL DEFAULT '';
CREATE TABLE clients (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id  BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    source     TEXT NOT NULL CHECK (source IN ('dhcp','hotspot','wireless','capsman')),
    mac        TEXT NOT NULL,
    ip         INET,
    name       TEXT NOT NULL DEFAULT '',
    detail     JSONB NOT NULL DEFAULT '{}',
    expires_at TIMESTAMPTZ,
    first_seen TIMESTAMPTZ NOT NULL,
    last_seen  TIMESTAMPTZ NOT NULL,
    connected  BOOLEAN NOT NULL DEFAULT true,
    UNIQUE (device_id, source, mac)
);
CREATE INDEX clients_tenant_mac  ON clients (tenant_id, mac);
CREATE INDEX clients_tenant_ip   ON clients (tenant_id, ip);
CREATE INDEX clients_tenant_name ON clients (tenant_id, lower(name));
CREATE INDEX clients_last_seen   ON clients (last_seen);
CREATE TABLE client_sources (
    device_id   BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    source      TEXT NOT NULL,
    tenant_id   BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    last_run_at TIMESTAMPTZ NOT NULL,
    last_ok_at  TIMESTAMPTZ,
    last_error  TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (device_id, source)
);
