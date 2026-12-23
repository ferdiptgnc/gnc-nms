-- Capacity forecast runs (stage 2c): the last success and the last failure per
-- tenant, so that stale or never computed forecasts can be told from fresh ones.
CREATE TABLE forecast_runs (
    tenant_id BIGINT PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    ok_at     TIMESTAMPTZ,
    failed_at TIMESTAMPTZ,
    error     TEXT
);
