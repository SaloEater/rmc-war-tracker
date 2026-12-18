package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// RoundSummary is one row of the rounds list.
type RoundSummary struct {
	Server          string    `json:"server"`
	RoundID         int       `json:"roundId"`
	StartedAt       time.Time `json:"startedAt"`
	DurationSeconds int       `json:"durationSeconds"`
	Ship            string    `json:"ship"`
	Planet          string    `json:"planet"`
	Outcome         string    `json:"outcome"`
	Winner          string    `json:"winner"`
	MarinePlayers   int       `json:"marinePlayers"`
	XenoPlayers     int       `json:"xenoPlayers"`
}

// RoundFilter narrows the rounds list. Empty fields are ignored.
type RoundFilter struct {
	Planet, Winner, Outcome, Server string
	Limit, Offset                   int
}

const roundCols = `server, round_id, started_at, duration_seconds, ship, planet, outcome, winner, marine_players, xeno_players`

func scanRound(row pgx.Row, r *RoundSummary, extra ...any) error {
	dest := append([]any{&r.Server, &r.RoundID, &r.StartedAt, &r.DurationSeconds, &r.Ship, &r.Planet,
		&r.Outcome, &r.Winner, &r.MarinePlayers, &r.XenoPlayers}, extra...)
	return row.Scan(dest...)
}

// ListRounds returns rounds newest first, plus the total matching the filter.
func (s *Store) ListRounds(ctx context.Context, f RoundFilter) ([]RoundSummary, int, error) {
	var where []string
	var args []any
	add := func(col, val string) {
		if val != "" {
			args = append(args, val)
			where = append(where, fmt.Sprintf("%s = $%d", col, len(args)))
		}
	}
	add("planet", f.Planet)
	add("winner", f.Winner)
	add("outcome", f.Outcome)
	add("server", f.Server)
	cond := ""
	if len(where) > 0 {
		cond = "WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM rounds `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT %s FROM rounds %s ORDER BY started_at DESC LIMIT $%d OFFSET $%d`,
		roundCols, cond, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []RoundSummary{}
	for rows.Next() {
		var r RoundSummary
		if err := scanRound(rows, &r); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// RosterEntry is one character on a round's roster.
type RosterEntry struct {
	CharacterID int64    `json:"characterId,omitempty"` // omitted for hidden players
	Name        string   `json:"name"`
	Job         string   `json:"job"`
	JobName     string   `json:"jobName,omitempty"` // display name from the game, when known
	JobHistory  []string `json:"jobHistory"`
	Side        string   `json:"side"`
	Minor       bool     `json:"minor"`
	Hidden      bool     `json:"hidden"`
	// From the game files, for laying the roster out as a hierarchy.
	Department string `json:"department,omitempty"` // e.g. "Medbay"
	Authority  int    `json:"authority"`            // marine chain of command; higher outranks lower
	// UnlockSeconds is the playtime the job requires before it can be taken.
	UnlockSeconds int `json:"unlockSeconds"`
	// RankLevel orders xenos by the rank word in their name ("Ancient",
	// "Young"), which the game awards for playtime in the caste. 0 = none.
	RankLevel int `json:"rankLevel"`
	Tier      int `json:"tier"` // xeno tier 0-3, 4 for queen and king, -1 unknown
}

// AwardEntry is a medal or royal jelly.
type AwardEntry struct {
	Kind     string `json:"kind"`
	Receiver string `json:"receiver"`
	Name     string `json:"name"`
	Citation string `json:"citation"`
	Giver    string `json:"giver"`
}

// RoundDetail is the full round page.
type RoundDetail struct {
	RoundSummary
	Gamemode   string        `json:"gamemode"`
	ResultText string        `json:"resultText"`
	Spectators int           `json:"spectators"`
	ReplayURL  string        `json:"replayUrl"`
	Roster     []RosterEntry `json:"roster"`
	Awards     []AwardEntry  `json:"awards"`
	Memorial   []string      `json:"memorial"`
}

// HiddenName replaces the character name of players who opted out.
const HiddenName = "[hidden]"

// GetRound returns one round by server and round number. If a server reused a
// round number, the most recent one wins.
func (s *Store) GetRound(ctx context.Context, server string, roundID int) (*RoundDetail, error) {
	var d RoundDetail
	var rawID int64
	err := scanRound(s.pool.QueryRow(ctx, `SELECT `+roundCols+`, gamemode, result_text, spectators, raw_id, (SELECT url FROM raw_replays WHERE id = raw_id)
		FROM rounds WHERE server = $1 AND round_id = $2 ORDER BY started_at DESC LIMIT 1`, server, roundID),
		&d.RoundSummary, &d.Gamemode, &d.ResultText, &d.Spectators, &rawID, &d.ReplayURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT c.id, COALESCE(NULLIF(p.ic_name, ''), c.ic_name), p.final_job, COALESCE(j.name, ''), p.jobs, p.side, p.minor, a.hidden,
			COALESCE(j.department, ''), COALESCE(j.authority, 0), COALESCE(j.tier, -1), COALESCE(j.unlock_seconds, 0), COALESCE(x.level, 0)
		FROM participations p JOIN characters c ON c.id = p.character_id JOIN accounts a ON a.guid = c.account_guid
			LEFT JOIN job_lookup j ON j.job_id = p.final_job
			LEFT JOIN xeno_ranks x ON p.side = 'xeno' AND x.word = split_part(p.ic_name, ' ', 1)
		WHERE p.raw_id = $1 ORDER BY p.side, p.minor, p.final_job, 2`, rawID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	d.Roster = []RosterEntry{}
	for rows.Next() {
		var e RosterEntry
		if err := rows.Scan(&e.CharacterID, &e.Name, &e.Job, &e.JobName, &e.JobHistory, &e.Side, &e.Minor, &e.Hidden, &e.Department, &e.Authority, &e.Tier, &e.UnlockSeconds, &e.RankLevel); err != nil {
			return nil, err
		}
		if e.Hidden {
			e.CharacterID, e.Name = 0, HiddenName
		}
		d.Roster = append(d.Roster, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if d.Awards, err = s.awards(ctx, `WHERE raw_id = $1 ORDER BY id`, rawID); err != nil {
		return nil, err
	}
	mrows, err := s.pool.Query(ctx, `SELECT name FROM memorial_entries WHERE raw_id = $1 ORDER BY id`, rawID)
	if err != nil {
		return nil, err
	}
	if d.Memorial, err = pgx.CollectRows(mrows, pgx.RowTo[string]); err != nil {
		return nil, err
	}
	if d.Memorial == nil {
		d.Memorial = []string{}
	}
	hidden, err := s.hiddenNames(ctx, []int64{rawID})
	if err != nil {
		return nil, err
	}
	for i := range d.Memorial {
		d.Memorial[i] = maskName(d.Memorial[i], hidden[rawID])
	}
	return &d, nil
}

// awards returns award rows with the names of hidden players masked.
func (s *Store) awards(ctx context.Context, cond string, args ...any) ([]AwardEntry, error) {
	rows, err := s.pool.Query(ctx, `SELECT raw_id, kind, receiver, name, citation, giver FROM awards `+cond, args...)
	if err != nil {
		return nil, err
	}
	out := []AwardEntry{}
	var rawIDs []int64
	var e AwardEntry
	var rawID int64
	if _, err := pgx.ForEachRow(rows, []any{&rawID, &e.Kind, &e.Receiver, &e.Name, &e.Citation, &e.Giver}, func() error {
		out = append(out, e)
		rawIDs = append(rawIDs, rawID)
		return nil
	}); err != nil {
		return nil, err
	}
	hidden, err := s.hiddenNames(ctx, rawIDs)
	if err != nil {
		return nil, err
	}
	for i := range out {
		names := hidden[rawIDs[i]]
		out[i].Receiver = maskName(out[i].Receiver, names)
		out[i].Giver = maskName(out[i].Giver, names)
		// Citations are free text and often address the receiver by name.
		for _, n := range names {
			out[i].Citation = strings.ReplaceAll(out[i].Citation, n, HiddenName)
		}
	}
	return out, nil
}

// hiddenNames returns, per round, the character names of players who opted
// out. Awards and the memorial hold names as plain text, so they have to be
// masked by name.
func (s *Store) hiddenNames(ctx context.Context, rawIDs []int64) (map[int64][]string, error) {
	out := map[int64][]string{}
	if len(rawIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT p.raw_id, COALESCE(NULLIF(p.ic_name, ''), c.ic_name)
		FROM participations p JOIN characters c ON c.id = p.character_id JOIN accounts a ON a.guid = c.account_guid
		WHERE a.hidden AND p.raw_id = ANY($1) AND COALESCE(NULLIF(p.ic_name, ''), c.ic_name) <> ''`, rawIDs)
	if err != nil {
		return nil, err
	}
	var rawID int64
	var name string
	_, err = pgx.ForEachRow(rows, []any{&rawID, &name}, func() error {
		out[rawID] = append(out[rawID], name)
		return nil
	})
	return out, err
}

// maskName hides s if it names one of the hidden characters, with or without
// a rank in front ("Captain David Diggle").
func maskName(s string, hidden []string) string {
	for _, n := range hidden {
		if s == n || strings.HasSuffix(s, " "+n) {
			return HiddenName
		}
		// A xeno's rank changes within a round; its bracketed tag does not.
		if i := strings.LastIndex(n, " ("); i >= 0 && strings.HasSuffix(n, ")") && strings.HasSuffix(s, n[i:]) {
			return HiddenName
		}
	}
	return s
}

// PlanetStats is the win record for one planet.
type PlanetStats struct {
	Planet             string     `json:"planet"`
	Rounds             int        `json:"rounds"`
	MarineWins         int        `json:"marineWins"`
	XenoWins           int        `json:"xenoWins"`
	Draws              int        `json:"draws"`
	Unclassified       int        `json:"unclassified"`
	AvgDurationSeconds int        `json:"avgDurationSeconds"`
	LastPlayedAt       *time.Time `json:"lastPlayedAt"`
}

// Planets returns the record for every planet, most played first.
func (s *Store) Planets(ctx context.Context) ([]PlanetStats, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT planet, count(*),
			count(*) FILTER (WHERE winner = 'marine'), count(*) FILTER (WHERE winner = 'xeno'),
			count(*) FILTER (WHERE winner = 'draw'), count(*) FILTER (WHERE winner = 'unknown'),
			coalesce(avg(duration_seconds), 0)::int, max(started_at)
		FROM rounds WHERE planet <> '' GROUP BY planet ORDER BY count(*) DESC, planet`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[PlanetStats])
	if out == nil {
		out = []PlanetStats{}
	}
	return out, err
}

// DailyStats is the result tally for one UTC day.
type DailyStats struct {
	Day        string `json:"day"` // YYYY-MM-DD
	Rounds     int    `json:"rounds"`
	MarineWins int    `json:"marineWins"`
	XenoWins   int    `json:"xenoWins"`
	Draws      int    `json:"draws"`
}

// Daily returns per-day tallies for the last n days that have rounds, oldest first.
func (s *Store) Daily(ctx context.Context, days int) ([]DailyStats, error) {
	if days <= 0 || days > 3650 {
		days = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT * FROM (
			SELECT to_char(started_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day, count(*)::int,
				count(*) FILTER (WHERE winner = 'marine')::int, count(*) FILTER (WHERE winner = 'xeno')::int,
				count(*) FILTER (WHERE winner = 'draw')::int
			FROM rounds GROUP BY 1 ORDER BY 1 DESC LIMIT $1
		) d ORDER BY day`, days)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[DailyStats])
	if out == nil {
		out = []DailyStats{}
	}
	return out, err
}

// CharacterHit is a search result.
type CharacterHit struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Rounds int    `json:"rounds"`
}

// SearchCharacters finds non-hidden characters whose name starts with q.
// Throwaway bodies (parasites, larvae) are left out.
func (s *Store) SearchCharacters(ctx context.Context, q string, limit int) ([]CharacterHit, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	// A xeno is also found by its bare letters: "sev" or "se-v" finds
	// SE-###-V. Only letters and digits of the query are compared with the
	// key, and "-" never matches (it is not NULL-safe to leave it empty).
	key := strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, strings.ToUpper(q))
	if key == "" {
		key = "-"
	}
	q = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(q))
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.ic_name, count(DISTINCT p.raw_id)::int
		FROM characters c JOIN accounts a ON a.guid = c.account_guid JOIN participations p ON p.character_id = c.id
		WHERE (lower(c.ic_name) LIKE $1 || '%' OR c.xeno_key LIKE $3 || '%') AND NOT a.hidden AND NOT p.minor
		GROUP BY c.id ORDER BY (c.xeno_key = $3) DESC NULLS LAST, 3 DESC, c.ic_name LIMIT $2`, q, limit, key)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[CharacterHit])
	if out == nil {
		out = []CharacterHit{}
	}
	return out, err
}

// OtherEntry is a further appearance of a character within one round.
type OtherEntry struct {
	Name    string `json:"name"`
	Job     string `json:"job"`
	JobName string `json:"jobName,omitempty"`
}

// CharacterRound is one round in a character's history.
type CharacterRound struct {
	RoundSummary
	Job     string `json:"job"`
	JobName string `json:"jobName,omitempty"`
	Name    string `json:"name"` // the name carried in that round
	// Also lists the character's other bodies in the same round: a xeno that
	// died and returned gets a new number and a second roster entry.
	Also []OtherEntry `json:"also,omitempty"`
	Side string       `json:"side"`
	Won  *bool        `json:"won"` // nil for draws, unclassified rounds and non-combatant sides
}

// CharacterDetail is the character page.
type CharacterDetail struct {
	ID          int64            `json:"id"`
	Name        string           `json:"name"`
	Xeno        bool             `json:"xeno"` // a xeno tag: name is a label like "SE-###-V"
	Rounds      []CharacterRound `json:"rounds"`
	Awards      []AwardEntry     `json:"awards"`
	TimesOnWall int              `json:"timesOnMemorial"`
}

// GetCharacter returns a character's history. Hidden characters are not found.
func (s *Store) GetCharacter(ctx context.Context, id int64) (*CharacterDetail, error) {
	d := CharacterDetail{ID: id}
	var hidden bool
	err := s.pool.QueryRow(ctx, `SELECT c.ic_name, c.xeno_key IS NOT NULL, a.hidden FROM characters c JOIN accounts a ON a.guid = c.account_guid WHERE c.id = $1`, id).
		Scan(&d.Name, &d.Xeno, &hidden)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && hidden) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT r.server, r.round_id, r.started_at, r.duration_seconds, r.ship, r.planet, r.outcome, r.winner,
			r.marine_players, r.xeno_players, p.final_job, COALESCE(j.name, ''), COALESCE(NULLIF(p.ic_name, ''), $2), p.side
		FROM (
			-- A xeno that dies and returns in the same round gets a new
			-- number and a second entry; the page lists the round once,
			-- preferring the body the player ended the round alive in.
			SELECT DISTINCT ON (raw_id) * FROM participations
			WHERE character_id = $1 AND NOT minor ORDER BY raw_id, observer, id
		) p JOIN rounds r ON r.raw_id = p.raw_id
			LEFT JOIN job_lookup j ON j.job_id = p.final_job
		ORDER BY r.started_at DESC LIMIT 500`, id, d.Name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	d.Rounds = []CharacterRound{}
	for rows.Next() {
		var cr CharacterRound
		if err := scanRound(rows, &cr.RoundSummary, &cr.Job, &cr.JobName, &cr.Name, &cr.Side); err != nil {
			return nil, err
		}
		if (cr.Winner == "marine" || cr.Winner == "xeno") && (cr.Side == "marine" || cr.Side == "xeno") {
			won := cr.Winner == cr.Side
			cr.Won = &won
		}
		d.Rounds = append(d.Rounds, cr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Entries beyond the one listed per round, in the same preference order.
	extra, err := s.pool.Query(ctx, `
		SELECT r.server, r.round_id, COALESCE(NULLIF(p.ic_name, ''), $2), p.final_job, COALESCE(j.name, '')
		FROM (
			SELECT *, row_number() OVER (PARTITION BY raw_id ORDER BY observer, id) AS rn
			FROM participations WHERE character_id = $1 AND NOT minor
		) p JOIN rounds r ON r.raw_id = p.raw_id LEFT JOIN job_lookup j ON j.job_id = p.final_job
		WHERE p.rn > 1 ORDER BY p.id`, id, d.Name)
	if err != nil {
		return nil, err
	}
	type roundKey struct {
		server string
		id     int
	}
	also := map[roundKey][]OtherEntry{}
	var k roundKey
	var o OtherEntry
	if _, err := pgx.ForEachRow(extra, []any{&k.server, &k.id, &o.Name, &o.Job, &o.JobName}, func() error {
		also[k] = append(also[k], o)
		return nil
	}); err != nil {
		return nil, err
	}
	for i := range d.Rounds {
		d.Rounds[i].Also = also[roundKey{d.Rounds[i].Server, d.Rounds[i].RoundID}]
	}

	// Awards and memorial entries hold names as plain text, so they are
	// matched against the name this character carried in the same round.
	// Award lines put the rank in front ("Captain David Diggle"), hence the
	// suffix match.
	named := func(col string) string {
		return ` EXISTS (SELECT 1 FROM participations p WHERE p.character_id = $1 AND NOT p.minor AND p.raw_id = t.raw_id
			AND (` + col + ` = COALESCE(NULLIF(p.ic_name, ''), $2)
				OR right(` + col + `, length(COALESCE(NULLIF(p.ic_name, ''), $2)) + 1) = ' ' || COALESCE(NULLIF(p.ic_name, ''), $2)
				-- A xeno may have grown since the award ("Young" then, "Elder"
				-- at round end); the bracketed tag and number stay the same.
				OR substring(` + col + ` from '\([^()]*\)$') = substring(p.ic_name from '\([^()]*\)$')))`
	}
	if d.Awards, err = s.awards(ctx, `t WHERE`+named("t.receiver")+` ORDER BY t.id DESC`, id, d.Name); err != nil {
		return nil, err
	}
	err = s.pool.QueryRow(ctx, `SELECT count(*) FROM memorial_entries t WHERE`+named("t.name"), id, d.Name).Scan(&d.TimesOnWall)
	return &d, err
}

// Totals is a quick overview used by the health endpoint and the CLI.
type Totals struct {
	RawReplays int        `json:"rawReplays"`
	Rounds     int        `json:"rounds"`
	Accounts   int        `json:"accounts"`
	Characters int        `json:"characters"`
	Latest     *time.Time `json:"latestRoundAt"`
}

// Totals counts what is stored.
func (s *Store) Totals(ctx context.Context) (Totals, error) {
	var t Totals
	err := s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM raw_replays), (SELECT count(*) FROM rounds),
		(SELECT count(*) FROM accounts), (SELECT count(*) FROM characters), (SELECT max(started_at) FROM rounds)`).
		Scan(&t.RawReplays, &t.Rounds, &t.Accounts, &t.Characters, &t.Latest)
	return t, err
}
