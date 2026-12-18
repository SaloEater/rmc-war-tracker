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
	// Character pages of the two, when they can be matched to the roster
	// of that round and the player is not hidden.
	ReceiverID int64 `json:"receiverId,omitempty"`
	GiverID    int64 `json:"giverId,omitempty"`
}

// NameRef is a name with a link to its character page where one is known.
type NameRef struct {
	Name        string `json:"name"`
	CharacterID int64  `json:"characterId,omitempty"`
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
	Memorial   []NameRef     `json:"memorial"`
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
	names, err := pgx.CollectRows(mrows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	people, err := s.roundPeople(ctx, []int64{rawID})
	if err != nil {
		return nil, err
	}
	d.Memorial = []NameRef{}
	var unknown []string
	for _, n := range names {
		name, id := resolveName(n, people[rawID])
		d.Memorial = append(d.Memorial, NameRef{Name: name, CharacterID: id})
		if id == 0 && name != HiddenName {
			unknown = append(unknown, name)
		}
	}
	// Someone who died and left before the end is on the memorial but not on
	// the final roster. Link them when exactly one known character has the name.
	elsewhere, err := s.uniqueByName(ctx, unknown)
	if err != nil {
		return nil, err
	}
	for i, m := range d.Memorial {
		if p, ok := elsewhere[m.Name]; ok && m.CharacterID == 0 {
			if p.hidden {
				d.Memorial[i].Name = HiddenName
			} else {
				d.Memorial[i].CharacterID = p.id
			}
		}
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
	people, err := s.roundPeople(ctx, rawIDs)
	if err != nil {
		return nil, err
	}
	for i := range out {
		in := people[rawIDs[i]]
		out[i].Receiver, out[i].ReceiverID = resolveName(out[i].Receiver, in)
		out[i].Giver, out[i].GiverID = resolveName(out[i].Giver, in)
		// Citations are free text and often address the receiver by name.
		for _, p := range in {
			if p.hidden {
				out[i].Citation = strings.ReplaceAll(out[i].Citation, p.name, HiddenName)
			}
		}
	}
	return out, nil
}

// person is one roster entry of a round, as needed to recognise a name
// written in an award or on the memorial.
type person struct {
	name   string
	id     int64
	hidden bool
}

// roundPeople returns the roster names of the given rounds. Awards and the
// memorial hold names as plain text, so they are linked and masked by name.
func (s *Store) roundPeople(ctx context.Context, rawIDs []int64) (map[int64][]person, error) {
	out := map[int64][]person{}
	if len(rawIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.raw_id, COALESCE(NULLIF(p.ic_name, ''), c.ic_name), c.id, a.hidden
		FROM participations p JOIN characters c ON c.id = p.character_id JOIN accounts a ON a.guid = c.account_guid
		WHERE p.raw_id = ANY($1) AND COALESCE(NULLIF(p.ic_name, ''), c.ic_name) <> ''
		ORDER BY a.hidden DESC, p.id`, rawIDs) // hidden first, so a shared name is masked rather than linked
	if err != nil {
		return nil, err
	}
	var rawID int64
	var p person
	_, err = pgx.ForEachRow(rows, []any{&rawID, &p.name, &p.id, &p.hidden}, func() error {
		out[rawID] = append(out[rawID], p)
		return nil
	})
	return out, err
}

// uniqueByName returns, for each given name, the one non-xeno character that
// carries it. Names shared by several characters are left out.
func (s *Store) uniqueByName(ctx context.Context, names []string) (map[string]person, error) {
	out := map[string]person{}
	if len(names) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.ic_name, min(c.id), bool_or(a.hidden)
		FROM characters c JOIN accounts a ON a.guid = c.account_guid
		WHERE c.ic_name = ANY($1) AND c.xeno_key IS NULL
		GROUP BY c.ic_name HAVING count(*) = 1`, names)
	if err != nil {
		return nil, err
	}
	var p person
	_, err = pgx.ForEachRow(rows, []any{&p.name, &p.id, &p.hidden}, func() error {
		out[p.name] = p
		return nil
	})
	return out, err
}

// resolveName finds whom a written name refers to among a round's roster. It
// returns the name to show (masked for hidden players) and the character to
// link to, or 0. The written form may put a rank in front ("Captain David
// Diggle"), and a xeno's rank word may have changed since ("Young" when
// awarded, "Elder" at round end) while its bracketed tag stays the same.
func resolveName(s string, people []person) (string, int64) {
	for _, p := range people {
		match := s == p.name || strings.HasSuffix(s, " "+p.name)
		if i := strings.LastIndex(p.name, " ("); !match && i >= 0 && strings.HasSuffix(p.name, ")") {
			match = strings.HasSuffix(s, p.name[i:])
		}
		if !match {
			continue
		}
		if p.hidden {
			return HiddenName, 0
		}
		return s, p.id
	}
	return s, 0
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

// Planets returns the record for every planet, most played first, counting
// rounds that started at or after since (the zero time counts all).
func (s *Store) Planets(ctx context.Context, since time.Time) ([]PlanetStats, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT planet, count(*),
			count(*) FILTER (WHERE winner = 'marine'), count(*) FILTER (WHERE winner = 'xeno'),
			count(*) FILTER (WHERE winner = 'draw'), count(*) FILTER (WHERE winner = 'unknown'),
			coalesce(avg(duration_seconds), 0)::int, max(started_at)
		FROM rounds WHERE planet <> '' AND started_at >= $1 GROUP BY planet ORDER BY count(*) DESC, planet`, since)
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

// Daily returns per-day tallies for the last n days that have rounds, oldest
// first, counting rounds that started at or after since.
func (s *Store) Daily(ctx context.Context, days int, since time.Time) ([]DailyStats, error) {
	if days <= 0 || days > 3650 {
		days = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT * FROM (
			SELECT to_char(started_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day, count(*)::int,
				count(*) FILTER (WHERE winner = 'marine')::int, count(*) FILTER (WHERE winner = 'xeno')::int,
				count(*) FILTER (WHERE winner = 'draw')::int
			FROM rounds WHERE started_at >= $2 GROUP BY 1 ORDER BY 1 DESC LIMIT $1
		) d ORDER BY day`, days, since)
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
