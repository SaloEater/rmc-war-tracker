package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Siege is one siege of the campaign.
type Siege struct {
	Planet    string    `json:"planet"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
	Winner    string    `json:"winner,omitempty"`
}

// RecordSiege stores a siege.
func (s *Store) RecordSiege(ctx context.Context, g Siege) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO sieges (planet, started_at, ended_at, winner) VALUES ($1, $2, $3, $4)`,
		g.Planet, g.StartedAt, g.EndedAt, g.Winner)
	return err
}

// LastSiege returns the most recent siege that has ended, or nil if there has been none.
func (s *Store) LastSiege(ctx context.Context) (*Siege, error) {
	var g Siege
	err := s.pool.QueryRow(ctx, `SELECT planet, started_at, ended_at, winner FROM sieges
		WHERE ended_at <= now() ORDER BY ended_at DESC LIMIT 1`).Scan(&g.Planet, &g.StartedAt, &g.EndedAt, &g.Winner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &g, err
}
