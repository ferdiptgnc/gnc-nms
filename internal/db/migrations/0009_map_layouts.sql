CREATE TABLE map_layouts (
  scope_key TEXT PRIMARY KEY,
  positions JSONB NOT NULL DEFAULT '{}',
  updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
