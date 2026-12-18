// Package store is the Postgres layer: raw replay storage, derived tables and
// the read queries behind the API.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"wartracker/internal/process"
	"wartracker/internal/replay"
)

//go:embed migrations/*.sql
var migrations embed.FS

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("store: not found")

// Store wraps a connection pool.
type Store struct {
	pool *pgxpool.Pool

	lookupMu sync.Mutex
	lookups  *process.Lookups // cached; cleared when game data is saved
}

// Open connects to Postgres.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: connecting: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// Migrate applies any migration files that have not run yet.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		var done bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		sql, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("store: migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name); err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// KnownURLs returns the set of replay URLs already stored.
func (s *Store) KnownURLs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT url FROM raw_replays`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	known := map[string]bool{}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		known[u] = true
	}
	return known, rows.Err()
}

// RawReplay is one stored metadata download.
type RawReplay struct {
	ID            int64
	URL           string
	Server        string
	RoundID       int
	FileStartedAt time.Time
	FinalYAML     string
	StartYAML     string
	ArchiveSize   int64
}

// SaveRaw stores a downloaded replay's metadata and returns its ID. Saving the
// same URL twice updates the stored copy.
func (s *Store) SaveRaw(ctx context.Context, r RawReplay) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO raw_replays (url, server, round_id, file_started_at, final_yaml, start_yaml, archive_size)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7)
		ON CONFLICT (url) DO UPDATE SET final_yaml = EXCLUDED.final_yaml, start_yaml = EXCLUDED.start_yaml,
			archive_size = EXCLUDED.archive_size, fetched_at = now()
		RETURNING id`,
		r.URL, r.Server, r.RoundID, r.FileStartedAt, r.FinalYAML, r.StartYAML, r.ArchiveSize).Scan(&id)
	return id, err
}

// PruneCharacters removes characters left without any round, which happens
// when a rule change regroups them (for example xenos merged by tag).
func (s *Store) PruneCharacters(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM characters c WHERE NOT EXISTS (SELECT 1 FROM participations p WHERE p.character_id = c.id)`)
	return tag.RowsAffected(), err
}

// RawIDs lists every stored raw replay, oldest first.
func (s *Store) RawIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT id FROM raw_replays ORDER BY file_started_at, id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// Process (re)builds the derived rows for one raw replay. It is idempotent.
func (s *Store) Process(ctx context.Context, rawID int64) error {
	var raw RawReplay
	var startYAML *string
	err := s.pool.QueryRow(ctx, `SELECT id, url, server, round_id, file_started_at, final_yaml, start_yaml FROM raw_replays WHERE id = $1`, rawID).
		Scan(&raw.ID, &raw.URL, &raw.Server, &raw.RoundID, &raw.FileStartedAt, &raw.FinalYAML, &startYAML)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	final, err := replay.ParseFinal([]byte(raw.FinalYAML))
	if err != nil {
		return err
	}
	lk, err := s.Lookups(ctx)
	if err != nil {
		return err
	}
	round := process.Derive(final, lk)

	startedAt, forkVersion := raw.FileStartedAt, ""
	if startYAML != nil {
		if st, err := replay.ParseStart([]byte(*startYAML)); err == nil {
			forkVersion = st.ForkVersion
			if t, err := st.StartedAt(); err == nil {
				startedAt = t
			}
		}
	}
	// The server name inside the metadata is authoritative: the host files
	// rounds from every game server under one folder. The folder name is only
	// a fallback.
	server := round.Server
	if server == "" {
		server = raw.Server
	}
	roundID := round.RoundID
	if roundID == 0 {
		roundID = raw.RoundID
	}

	marines, xenos := map[string]bool{}, map[string]bool{}
	for _, p := range round.Participations {
		if p.Minor {
			continue // ghosts hopping into parasites would inflate the hive's head count
		}
		switch p.Side {
		case process.SideMarine:
			marines[p.AccountGUID] = true
		case process.SideXeno:
			xenos[p.AccountGUID] = true
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM rounds WHERE raw_id = $1`, rawID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO rounds (raw_id, server, round_id, started_at, duration_seconds, gamemode, ship, planet,
			outcome, winner, result_text, fork_version, marine_players, xeno_players, spectators)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		rawID, server, roundID, startedAt, int(round.Duration.Seconds()), round.Gamemode, round.Ship, round.Planet,
		string(round.Outcome), string(round.Winner), round.End.ResultText, forkVersion,
		len(marines), len(xenos), round.Spectators); err != nil {
		return err
	}

	for _, p := range round.Participations {
		if p.AccountGUID == "" {
			continue
		}
		// Keep the username from the most recent round we have seen.
		if _, err := tx.Exec(ctx, `
			INSERT INTO accounts (guid, username, updated_at) VALUES ($1, $2, $3)
			ON CONFLICT (guid) DO UPDATE SET username = EXCLUDED.username, updated_at = EXCLUDED.updated_at
			WHERE accounts.updated_at <= EXCLUDED.updated_at`,
			p.AccountGUID, p.Username, startedAt); err != nil {
			return err
		}
		var charID int64
		if p.Xeno != nil {
			// One character per xeno tag. The label prefers the split form
			// ("SE-###-V") over the run-together one a queen round gives.
			err = tx.QueryRow(ctx, `
				INSERT INTO characters (account_guid, ic_name, xeno_key) VALUES ($1, $2, $3)
				ON CONFLICT (account_guid, xeno_key) WHERE xeno_key IS NOT NULL DO UPDATE SET ic_name =
					CASE WHEN position('#' in EXCLUDED.ic_name) > 0 THEN EXCLUDED.ic_name ELSE characters.ic_name END
				RETURNING id`, p.AccountGUID, p.Xeno.Label, p.Xeno.Key).Scan(&charID)
		} else {
			err = tx.QueryRow(ctx, `
				INSERT INTO characters (account_guid, ic_name) VALUES ($1, $2)
				ON CONFLICT (account_guid, ic_name) WHERE xeno_key IS NULL DO UPDATE SET ic_name = EXCLUDED.ic_name
				RETURNING id`, p.AccountGUID, p.ICName).Scan(&charID)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO participations (raw_id, character_id, ic_name, jobs, final_job, side, observer, minor)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			rawID, charID, p.ICName, p.Jobs, p.FinalJob, string(p.Side), p.Observer, p.Minor); err != nil {
			return err
		}
	}
	for _, a := range round.End.Awards {
		if _, err := tx.Exec(ctx, `INSERT INTO awards (raw_id, kind, receiver, name, citation, giver) VALUES ($1,$2,$3,$4,$5,$6)`,
			rawID, a.Kind, a.Receiver, a.Name, a.Citation, a.Giver); err != nil {
			return err
		}
	}
	for _, name := range round.End.Memorial {
		if _, err := tx.Exec(ctx, `INSERT INTO memorial_entries (raw_id, name) VALUES ($1,$2)`, rawID, name); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
