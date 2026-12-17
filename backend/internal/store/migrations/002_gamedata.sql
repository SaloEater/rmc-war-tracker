-- Reference data synced from the RMC-14 repository.

-- Jobs are upserted and never deleted, so jobs the game has since removed
-- still resolve for old rounds.
CREATE TABLE job_lookup (
    job_id        text PRIMARY KEY,
    name          text NOT NULL,
    side          text NOT NULL,
    source_commit text NOT NULL,
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- Result sentences accumulate: when the game rewords one, the old wording
-- stays here so rounds played before the change still classify.
CREATE TABLE outcome_texts (
    text         text PRIMARY KEY,
    outcome      text NOT NULL,
    loc_key      text NOT NULL,
    first_commit text NOT NULL,
    added_at     timestamptz NOT NULL DEFAULT now()
);
