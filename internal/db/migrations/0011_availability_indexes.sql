-- Lookups by device (transition, delete, ON DELETE SET NULL) and the reports'
-- overlap query, which has no lower bound on started_at.
CREATE INDEX dsp_device_time ON device_status_periods(device_id, started_at);
CREATE INDEX dsp_tenant_end ON device_status_periods(tenant_id, (COALESCE(ended_at, 'infinity'::timestamptz)));
