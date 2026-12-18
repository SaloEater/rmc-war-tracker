package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// CreateSession records a login. The account row is created if this player
// has never appeared in a replay, so the hide switch also covers rounds they
// play later.
func (s *Store) CreateSession(ctx context.Context, token, guid string, ttl time.Duration) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// The epoch timestamp lets the first replay that features the player
	// fill in the username.
	if _, err := tx.Exec(ctx, `INSERT INTO accounts (guid, username, updated_at) VALUES ($1, '', 'epoch') ON CONFLICT (guid) DO NOTHING`, guid); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash, account_guid, expires_at) VALUES ($1, $2, $3)`,
		hashToken(token), guid, time.Now().Add(ttl)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SessionAccount returns the account a session cookie belongs to, or
// ErrNotFound if it is unknown or expired.
func (s *Store) SessionAccount(ctx context.Context, token string) (string, error) {
	var guid string
	err := s.pool.QueryRow(ctx, `SELECT account_guid::text FROM sessions WHERE token_hash = $1 AND expires_at > now()`, hashToken(token)).Scan(&guid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return guid, err
}

// DeleteSession logs one browser out.
func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hashToken(token))
	return err
}

// AccountByUsername finds an account by its in-game username, ignoring case.
// Only the development login uses it.
func (s *Store) AccountByUsername(ctx context.Context, username string) (string, error) {
	var guid string
	err := s.pool.QueryRow(ctx, `SELECT guid::text FROM accounts WHERE lower(username) = lower($1) ORDER BY updated_at DESC LIMIT 1`, username).Scan(&guid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return guid, err
}

// OwnCharacter is one of the logged-in player's characters.
type OwnCharacter struct {
	ID           int64      `json:"id"`
	Name         string     `json:"name"`
	Rounds       int        `json:"rounds"`
	LastPlayedAt *time.Time `json:"lastPlayedAt"`
}

// Profile is what a logged-in player sees about themselves.
type Profile struct {
	Username   string         `json:"username"` // empty until the player shows up in a replay
	Hidden     bool           `json:"hidden"`
	Characters []OwnCharacter `json:"characters"`
}

// GetProfile returns the player's own data, hidden or not.
func (s *Store) GetProfile(ctx context.Context, guid string) (*Profile, error) {
	var p Profile
	err := s.pool.QueryRow(ctx, `SELECT username, hidden FROM accounts WHERE guid = $1`, guid).Scan(&p.Username, &p.Hidden)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	// Throwaway bodies (parasites, larvae) are left out, as in search.
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.ic_name, count(DISTINCT p.raw_id), max(r.started_at)
		FROM characters c JOIN participations p ON p.character_id = c.id AND NOT p.minor
			JOIN rounds r ON r.raw_id = p.raw_id
		WHERE c.account_guid = $1
		GROUP BY c.id, c.ic_name ORDER BY 3 DESC, c.ic_name LIMIT 200`, guid)
	if err != nil {
		return nil, err
	}
	if p.Characters, err = pgx.CollectRows(rows, pgx.RowToStructByPos[OwnCharacter]); err != nil {
		return nil, err
	}
	if p.Characters == nil {
		p.Characters = []OwnCharacter{}
	}
	return &p, nil
}

// SetHidden turns public display of a player's characters off or on.
func (s *Store) SetHidden(ctx context.Context, guid string, hidden bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE accounts SET hidden = $2 WHERE guid = $1`, guid, hidden)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
