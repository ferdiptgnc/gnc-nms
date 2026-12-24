-- Neighbours learned from LLDP, CDP and MikroTik discovery.
ALTER TABLE devices ADD COLUMN lldp_chassis_id TEXT NOT NULL DEFAULT '';
-- The last collection that read every table: older rows are missing.
ALTER TABLE devices ADD COLUMN neighbors_at TIMESTAMPTZ;

CREATE TABLE neighbors (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  device_id BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  protocol TEXT NOT NULL CHECK (protocol IN ('lldp','cdp','mndp')),
  local_port_id BIGINT REFERENCES ports(id) ON DELETE SET NULL,
  local_port_name TEXT NOT NULL DEFAULT '',
  remote_chassis_id TEXT NOT NULL DEFAULT '',
  remote_sys_name TEXT NOT NULL DEFAULT '',
  remote_port TEXT NOT NULL DEFAULT '',
  remote_port_descr TEXT NOT NULL DEFAULT '',
  remote_mgmt_ip TEXT NOT NULL DEFAULT '',
  remote_platform TEXT NOT NULL DEFAULT '',
  remote_device_id BIGINT REFERENCES devices(id) ON DELETE SET NULL,
  remote_port_id BIGINT REFERENCES ports(id) ON DELETE SET NULL,
  first_seen TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (device_id, protocol, local_port_name, remote_chassis_id, remote_port)
);
CREATE INDEX neighbors_remote ON neighbors(remote_device_id);
