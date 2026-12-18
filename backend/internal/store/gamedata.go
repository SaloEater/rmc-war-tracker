package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"wartracker/internal/gamedata"
	"wartracker/internal/process"
)

// GameDataChange says what a sync altered.
type GameDataChange struct {
	JobsChanged int // new jobs, or jobs whose name or side changed
	NewOutcomes int // result sentences not seen before
}

// Changed reports whether derived rows may now be stale.
func (c GameDataChange) Changed() bool { return c.JobsChanged > 0 || c.NewOutcomes > 0 }

// SaveGameData stores one revision of the game's reference data. Nothing is
// ever deleted: old jobs and old sentences keep working for old rounds.
func (s *Store) SaveGameData(ctx context.Context, d *gamedata.Data) (GameDataChange, error) {
	var ch GameDataChange
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ch, err
	}
	defer tx.Rollback(ctx)
	for _, j := range d.Jobs {
		tag, err := tx.Exec(ctx, `
			INSERT INTO job_lookup (job_id, name, side, department, authority, tier, unlock_seconds, source_commit)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (job_id) DO UPDATE SET name = EXCLUDED.name, side = EXCLUDED.side,
				department = EXCLUDED.department, authority = EXCLUDED.authority, tier = EXCLUDED.tier,
				unlock_seconds = EXCLUDED.unlock_seconds,
				source_commit = EXCLUDED.source_commit, updated_at = now()
			WHERE (job_lookup.name, job_lookup.side, job_lookup.department, job_lookup.authority, job_lookup.tier, job_lookup.unlock_seconds)
				IS DISTINCT FROM (EXCLUDED.name, EXCLUDED.side, EXCLUDED.department, EXCLUDED.authority, EXCLUDED.tier, EXCLUDED.unlock_seconds)`,
			j.ID, j.Name, j.Side, j.Department, j.Authority, j.Tier, j.UnlockSeconds, d.Commit)
		if err != nil {
			return ch, err
		}
		ch.JobsChanged += int(tag.RowsAffected())
	}
	for _, o := range d.Outcomes {
		tag, err := tx.Exec(ctx, `
			INSERT INTO outcome_texts (text, outcome, loc_key, first_commit) VALUES ($1, $2, $3, $4)
			ON CONFLICT (text) DO NOTHING`, o.Text, o.Outcome, o.Key, d.Commit)
		if err != nil {
			return ch, err
		}
		ch.NewOutcomes += int(tag.RowsAffected())
	}
	// Rank words only affect how a roster is ordered when read, so a change
	// here needs no reprocessing and is not counted.
	for _, r := range d.Ranks {
		if _, err := tx.Exec(ctx, `
			INSERT INTO xeno_ranks (word, level, loc_key) VALUES ($1, $2, $3)
			ON CONFLICT (word) DO UPDATE SET level = GREATEST(xeno_ranks.level, EXCLUDED.level), loc_key = EXCLUDED.loc_key`,
			r.Word, r.Level, r.Key); err != nil {
			return ch, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return ch, err
	}
	s.lookupMu.Lock()
	s.lookups = nil
	s.lookupMu.Unlock()
	return ch, nil
}

// Lookups returns the synced reference data, cached in memory until the next
// SaveGameData. Before the first sync it is empty and the built-in rules apply.
func (s *Store) Lookups(ctx context.Context) (*process.Lookups, error) {
	s.lookupMu.Lock()
	defer s.lookupMu.Unlock()
	if s.lookups != nil {
		return s.lookups, nil
	}
	lk := &process.Lookups{JobSides: map[string]process.Side{}}
	rows, err := s.pool.Query(ctx, `SELECT job_id, side FROM job_lookup`)
	if err != nil {
		return nil, err
	}
	var id, side string
	if _, err := pgx.ForEachRow(rows, []any{&id, &side}, func() error {
		lk.JobSides[id] = process.Side(side)
		return nil
	}); err != nil {
		return nil, err
	}
	// Longest first, so a sentence that happens to be the start of another
	// cannot shadow it.
	rows, err = s.pool.Query(ctx, `SELECT text, outcome FROM outcome_texts ORDER BY length(text) DESC, text`)
	if err != nil {
		return nil, err
	}
	var text, outcome string
	if _, err := pgx.ForEachRow(rows, []any{&text, &outcome}, func() error {
		lk.Outcomes = append(lk.Outcomes, process.OutcomeSentence{Text: text, Outcome: process.Outcome(outcome)})
		return nil
	}); err != nil {
		return nil, err
	}
	s.lookups = lk
	return lk, nil
}
