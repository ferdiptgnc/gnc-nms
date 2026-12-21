-- A poller that stored rows on a device stays listed there while its table
-- is empty (no hotspot users at night); the mark goes with the state row
-- when the poller's data is cleared.
ALTER TABLE poller_state ADD COLUMN had_rows BOOLEAN NOT NULL DEFAULT false;
UPDATE poller_state s SET had_rows = true
WHERE s.rows > 0 OR EXISTS (SELECT 1 FROM poller_rows r WHERE r.device_id = s.device_id AND r.poller_id = s.poller_id);
