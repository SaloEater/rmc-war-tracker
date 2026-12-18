-- Playtime a job requires before it can be taken (its longest single requirement).
ALTER TABLE job_lookup ADD COLUMN unlock_seconds int NOT NULL DEFAULT 0;
