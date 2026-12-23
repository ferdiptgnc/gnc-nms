-- Demo availability history, for the development stack only: scripts/dev-stack.sh
-- applies it after the seed. Never run it against real data.
--
-- Each demo device gets closed periods from 30 days ago up to its first recorded
-- period (or up to now when it has none), so recorded rows are never touched or
-- overlapped. Once a device's history reaches back 30 days nothing is left to
-- fill, which makes a second run insert nothing.
\set ON_ERROR_STOP on
BEGIN;

-- The recorder locks the device row before it writes a period: holding the same
-- lock keeps a first poll from landing between reading the window and filling it.
DO $$
BEGIN
    PERFORM 1 FROM devices d JOIN tenants t ON t.id = d.tenant_id
    WHERE t.slug IN ('demo', 'contoh') FOR NO KEY UPDATE OF d;
END $$;

WITH demo(slug, hostname) AS (VALUES
    ('demo', 'cisco-core-01'),
    ('demo', 'mikrotik-edge-01'),
    ('demo', 'ruijie-dist-01'),
    ('demo', 'fortigate-hq-01'),
    ('demo', 'aruba-ap-lobby'),
    ('contoh', 'router-cabang-bogor')
),
win AS (
    SELECT d.id, d.tenant_id, d.hostname,
           date_trunc('second', now() - interval '30 days') AS win_start,
           COALESCE((SELECT min(p.started_at) FROM device_status_periods p WHERE p.device_id = d.id), now()) AS win_end
    FROM demo
    JOIN tenants t ON t.slug = demo.slug
    JOIN devices d ON d.tenant_id = t.id AND d.hostname = demo.hostname
),
-- Outages, counted in days back from the last full day (WIB) of the window.
-- Every other device stays clean.
plan(hostname, days_back, at_time, length) AS (VALUES
    ('router-cabang-bogor', 0, time '08:12', interval '5 hours 16 minutes'),
    ('mikrotik-edge-01', 2, time '02:13', interval '4 minutes'),
    ('mikrotik-edge-01', 6, time '14:41', interval '4 minutes')
),
outage AS (
    SELECT w.id, o.started, o.started + p.length AS ended
    FROM win w
    JOIN plan p USING (hostname)
    CROSS JOIN LATERAL (
        SELECT (date_trunc('day', w.win_end AT TIME ZONE 'Asia/Jakarta')
                - make_interval(days => 1 + p.days_back) + p.at_time) AT TIME ZONE 'Asia/Jakarta' AS started
    ) o
    WHERE o.started > w.win_start AND o.started + p.length < w.win_end
),
-- Where the status changes; each period ends where the next one starts.
cuts AS (
    SELECT id, win_start AS at, 'up' AS status FROM win
    UNION ALL SELECT id, started, 'down' FROM outage
    UNION ALL SELECT id, ended, 'up' FROM outage
),
spans AS (
    SELECT id, status, at AS started_at, lead(at) OVER (PARTITION BY id ORDER BY at) AS next_at FROM cuts
),
inserted AS (
    INSERT INTO device_status_periods(tenant_id, device_id, hostname, status, reason, started_at, ended_at)
    SELECT w.tenant_id, w.id, w.hostname, s.status,
           CASE s.status WHEN 'down' THEN 'no_response' ELSE '' END,
           s.started_at, COALESCE(s.next_at, w.win_end)
    FROM spans s
    JOIN win w USING (id)
    WHERE w.win_start < w.win_end
    RETURNING 1
)
SELECT format('  availability history: %s periods inserted', count(*)) FROM inserted;

COMMIT;
