CREATE TABLE client_pools (
    device_id  BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    used       INT NOT NULL,
    size       INT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (device_id, name)
);
