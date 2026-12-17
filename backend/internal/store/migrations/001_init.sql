-- Raw replay metadata: the source of truth. Everything else is derived from
-- it and can be rebuilt with `wartracker reprocess`.
CREATE TABLE raw_replays (
    id              BIGSERIAL PRIMARY KEY,
    url             TEXT NOT NULL UNIQUE,
    server          TEXT NOT NULL,
    round_id        INTEGER NOT NULL,
    file_started_at TIMESTAMPTZ NOT NULL,  -- from the file name
    final_yaml      TEXT NOT NULL,         -- _replay/replay_final.yml verbatim
    start_yaml      TEXT,                  -- _replay/replay.yml verbatim
    archive_size    BIGINT NOT NULL,
    fetched_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX raw_replays_server_round ON raw_replays (server, round_id);

CREATE TABLE accounts (
    guid       UUID PRIMARY KEY,
    username   TEXT NOT NULL,
    hidden     BOOLEAN NOT NULL DEFAULT FALSE,  -- player opted out of public display
    updated_at TIMESTAMPTZ NOT NULL
);

-- A character is an in-character name owned by an account.
CREATE TABLE characters (
    id           BIGSERIAL PRIMARY KEY,
    account_guid UUID NOT NULL REFERENCES accounts (guid),
    ic_name      TEXT NOT NULL,
    UNIQUE (account_guid, ic_name)
);
CREATE INDEX characters_name_lower ON characters (lower(ic_name) text_pattern_ops);

CREATE TABLE rounds (
    raw_id           BIGINT PRIMARY KEY REFERENCES raw_replays (id) ON DELETE CASCADE,
    server           TEXT NOT NULL,
    round_id         INTEGER NOT NULL,
    started_at       TIMESTAMPTZ NOT NULL,
    duration_seconds INTEGER NOT NULL,
    gamemode         TEXT NOT NULL,
    ship             TEXT NOT NULL,
    planet           TEXT NOT NULL,
    outcome          TEXT NOT NULL,   -- MajorMarineVictory ... Unclassified
    winner           TEXT NOT NULL,   -- marine | xeno | draw | unknown
    result_text      TEXT NOT NULL,
    fork_version     TEXT NOT NULL DEFAULT '',
    marine_players   INTEGER NOT NULL,  -- distinct accounts per side, throwaway bodies excluded
    xeno_players     INTEGER NOT NULL,
    spectators       INTEGER NOT NULL
);
CREATE INDEX rounds_started ON rounds (started_at DESC);
CREATE INDEX rounds_planet ON rounds (planet, started_at DESC);
CREATE INDEX rounds_server_round ON rounds (server, round_id);

CREATE TABLE participations (
    id           BIGSERIAL PRIMARY KEY,
    raw_id       BIGINT NOT NULL REFERENCES rounds (raw_id) ON DELETE CASCADE,
    character_id BIGINT NOT NULL REFERENCES characters (id),
    jobs         TEXT[] NOT NULL,   -- current job first, then history
    final_job    TEXT NOT NULL,
    side         TEXT NOT NULL,     -- marine | xeno | survivor | other | unknown
    observer     BOOLEAN NOT NULL,  -- ended the round as a ghost
    minor        BOOLEAN NOT NULL   -- parasite, lesser drone, larva
);
CREATE INDEX participations_round ON participations (raw_id);
CREATE INDEX participations_character ON participations (character_id);

CREATE TABLE awards (
    id       BIGSERIAL PRIMARY KEY,
    raw_id   BIGINT NOT NULL REFERENCES rounds (raw_id) ON DELETE CASCADE,
    kind     TEXT NOT NULL,   -- medal | jelly
    receiver TEXT NOT NULL,
    name     TEXT NOT NULL,
    citation TEXT NOT NULL,
    giver    TEXT NOT NULL
);
CREATE INDEX awards_round ON awards (raw_id);
CREATE INDEX awards_receiver ON awards (receiver);

CREATE TABLE memorial_entries (
    id     BIGSERIAL PRIMARY KEY,
    raw_id BIGINT NOT NULL REFERENCES rounds (raw_id) ON DELETE CASCADE,
    name   TEXT NOT NULL
);
CREATE INDEX memorial_round ON memorial_entries (raw_id);
CREATE INDEX memorial_name ON memorial_entries (name);
