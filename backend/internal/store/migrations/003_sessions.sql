-- Logged-in browsers. Only a hash of the cookie value is stored, so a copy
-- of this table cannot be used to impersonate anyone.
CREATE TABLE sessions (
    token_hash   bytea PRIMARY KEY,
    account_guid uuid NOT NULL REFERENCES accounts (guid),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
CREATE INDEX sessions_account ON sessions (account_guid);
