-- How many responders were new devices (found minus already-known IPs).
ALTER TABLE discovery_jobs ADD COLUMN created INT NOT NULL DEFAULT 0;
