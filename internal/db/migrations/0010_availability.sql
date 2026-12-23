-- Monthly availability (stage 2b): confirmed status periods per device and the
-- intervals in which GNC NMS itself was not monitoring.
ALTER TABLE tenants ADD COLUMN sla_target NUMERIC(6,3) NOT NULL DEFAULT 99.5 CHECK (sla_target BETWEEN 90 AND 100);

-- hostname is a copy so the history survives deleting the device.
CREATE TABLE device_status_periods (
    id         BIGSERIAL PRIMARY KEY,
    tenant_id  BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id  BIGINT REFERENCES devices(id) ON DELETE SET NULL,
    hostname   TEXT NOT NULL,
    status     TEXT NOT NULL CHECK (status IN ('up','down','unreachable')),
    reason     TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL,
    ended_at   TIMESTAMPTZ
);
CREATE UNIQUE INDEX dsp_open_unique ON device_status_periods(device_id) WHERE ended_at IS NULL;
CREATE INDEX dsp_tenant_time ON device_status_periods(tenant_id, started_at);

CREATE TABLE monitor_gaps (
    id         BIGSERIAL PRIMARY KEY,
    started_at TIMESTAMPTZ NOT NULL,
    ended_at   TIMESTAMPTZ NOT NULL
);

CREATE TABLE monitor_heartbeat (
    id      INT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    beat_at TIMESTAMPTZ NOT NULL
);
