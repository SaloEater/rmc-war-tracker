-- Sieges of the campaign. The end of the latest one starts the "current"
-- period that the front page counts from.
CREATE TABLE sieges (
    id         bigserial PRIMARY KEY,
    planet     text        NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at   timestamptz NOT NULL,
    winner     text        NOT NULL DEFAULT '',   -- marine, xeno, or '' while undecided
    CHECK (ended_at >= started_at)
);
CREATE INDEX sieges_ended ON sieges (ended_at);
