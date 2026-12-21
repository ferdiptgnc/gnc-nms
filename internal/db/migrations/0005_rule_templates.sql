-- Ready-made alert rules from poller packs (Phase 1b): a rule switched on
-- from a template remembers its key, once per tenant.
ALTER TABLE alert_rules ADD COLUMN template TEXT;
CREATE UNIQUE INDEX alert_rules_tenant_template ON alert_rules (tenant_id, template) WHERE template IS NOT NULL;
