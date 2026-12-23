-- Capacity forecast (stage 2c): the items of the last run per tenant. points
-- holds one daily maximum per day, oldest first, null for a day without data.
CREATE TABLE capacity_forecasts (
    id            BIGSERIAL PRIMARY KEY,
    tenant_id     BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id     BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    kind          TEXT NOT NULL CHECK (kind IN ('pool','port','memory')),
    subject       TEXT NOT NULL DEFAULT '',
    current       DOUBLE PRECISION NOT NULL,
    slope_per_day DOUBLE PRECISION NOT NULL,
    threshold     DOUBLE PRECISION NOT NULL,
    crosses_at    TIMESTAMPTZ NOT NULL,
    r2            DOUBLE PRECISION NOT NULL,
    points        JSONB NOT NULL,
    computed_at   TIMESTAMPTZ NOT NULL
);
CREATE INDEX cf_tenant_cross ON capacity_forecasts(tenant_id, crosses_at);
