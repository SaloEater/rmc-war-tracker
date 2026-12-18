-- Words the game puts in front of a xeno's name for playtime in the caste
-- ("Ancient", "Veteran"), with their order. Synced from the locale files.
CREATE TABLE xeno_ranks (
    word    text PRIMARY KEY,
    level   int  NOT NULL,   -- 0 lowest; higher means more playtime
    loc_key text NOT NULL
);
