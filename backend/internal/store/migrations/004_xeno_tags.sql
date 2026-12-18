-- Xenos are grouped by their tag (the prefix and postfix the player chose)
-- instead of by full name, which changes every round.

-- NULL for ordinary characters; prefix+postfix for a xeno, whose ic_name is
-- then a label such as "SE-###-V".
ALTER TABLE characters ADD COLUMN xeno_key text;
ALTER TABLE characters DROP CONSTRAINT characters_account_guid_ic_name_key;
CREATE UNIQUE INDEX characters_named ON characters (account_guid, ic_name) WHERE xeno_key IS NULL;
CREATE UNIQUE INDEX characters_xeno ON characters (account_guid, xeno_key) WHERE xeno_key IS NOT NULL;

-- The name the character carried in that round, e.g. "Elder Drone (SE-421-V)".
ALTER TABLE participations ADD COLUMN ic_name text NOT NULL DEFAULT '';
