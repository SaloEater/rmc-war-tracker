-- Where a job sits in its side's hierarchy, synced from the game files.
ALTER TABLE job_lookup
    ADD COLUMN department text NOT NULL DEFAULT '',
    ADD COLUMN authority  int  NOT NULL DEFAULT 0,   -- marine chain of command
    ADD COLUMN tier       int  NOT NULL DEFAULT -1;  -- xeno tier, 4 = queen/king, -1 = unknown
