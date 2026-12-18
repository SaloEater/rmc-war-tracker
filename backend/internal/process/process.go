// Package process turns raw replay metadata into the facts the site shows:
// who won, who fought on which side, and who was decorated. Everything here
// is a pure function of the raw file, so it can be re-run over stored history
// whenever the rules or lookup tables change.
package process

import (
	"regexp"
	"strings"
	"time"

	"wartracker/internal/replay"
)

// Side is a faction in a round.
type Side string

const (
	SideMarine   Side = "marine"
	SideXeno     Side = "xeno"
	SideSurvivor Side = "survivor" // colonists on the planet
	SideOther    Side = "other"    // corporate, press and similar
	SideUnknown  Side = "unknown"
)

// Winner is the campaign-level result of a round.
type Winner string

const (
	WinnerMarine  Winner = "marine"
	WinnerXeno    Winner = "xeno"
	WinnerDraw    Winner = "draw"
	WinnerUnknown Winner = "unknown" // admin events and custom rounds
)

// Outcome mirrors RMC-14's DistressSignalRuleResult enum, plus Unclassified.
type Outcome string

const (
	MajorMarineVictory Outcome = "MajorMarineVictory"
	MinorMarineVictory Outcome = "MinorMarineVictory"
	MajorXenoVictory   Outcome = "MajorXenoVictory"
	MinorXenoVictory   Outcome = "MinorXenoVictory"
	AllDied            Outcome = "AllDied"
	SelfDestruct       Outcome = "SelfDestruct"
	NoResult           Outcome = "None"
	Unclassified       Outcome = "Unclassified"
)

// outcomeRules maps a distinctive fragment of each result sentence to its
// outcome. Source of truth:
// Resources/Locale/en-US/_RMC14/game-presets/distress-signal-preset.ftl
var outcomeRules = []struct {
	fragment string
	outcome  Outcome
	winner   Winner
}{
	{"last of the xenonids were purged", MajorMarineVictory, WinnerMarine},
	{"With the queen eliminated, the xenonid hive collapses", MajorMarineVictory, WinnerMarine},
	{"The queen has been eliminated, and with her", MinorMarineVictory, WinnerMarine},
	{"With no prey left to hunt", MajorXenoVictory, WinnerXeno},
	{"eliminating the threat in orbit", MinorXenoVictory, WinnerXeno},
	{"All hands were lost", MinorXenoVictory, WinnerXeno},
	{"Neither marines nor xenonids survived", AllDied, WinnerDraw},
	{"scuttled by emergency reactor overload", SelfDestruct, WinnerDraw},
	{"ARES 3.2 Log Error", NoResult, WinnerUnknown},
}

// OutcomeSentence is a complete result sentence taken from the game's
// localisation files.
type OutcomeSentence struct {
	Text    string
	Outcome Outcome
}

// Lookups is reference data synced from the game repository. It refines the
// built-in rules; a nil *Lookups means "built-in rules only".
type Lookups struct {
	JobSides map[string]Side   // job prototype ID -> faction
	Outcomes []OutcomeSentence // every result sentence seen so far
}

// WinnerOf maps a result to the side that the campaign credits with it.
func WinnerOf(o Outcome) Winner {
	switch o {
	case MajorMarineVictory, MinorMarineVictory:
		return WinnerMarine
	case MajorXenoVictory, MinorXenoVictory:
		return WinnerXeno
	case AllDied, SelfDestruct:
		return WinnerDraw
	}
	return WinnerUnknown
}

// ClassifyOutcome determines the result from the round-end text. Sentences
// synced from the game are tried first, then the built-in fragments, which
// also cover wording from before the first sync.
func ClassifyOutcome(roundEndText string, lk *Lookups) (Outcome, Winner) {
	if lk != nil && len(lk.Outcomes) > 0 {
		plain := StripMarkup(roundEndText)
		for _, s := range lk.Outcomes {
			if s.Text != "" && strings.Contains(plain, s.Text) {
				return s.Outcome, WinnerOf(s.Outcome)
			}
		}
	}
	for _, r := range outcomeRules {
		if strings.Contains(roundEndText, r.fragment) {
			return r.outcome, r.winner
		}
	}
	return Unclassified, WinnerUnknown
}

// Award is a medal (marines) or royal jelly (xenos) listed at round end.
type Award struct {
	Kind     string // "medal" or "jelly"
	Receiver string
	Name     string
	Citation string
	Giver    string
}

// EndText is the structured content of roundEndText.
type EndText struct {
	ResultText string   // first non-empty line, markup removed
	Memorial   []string // marines whose dog tags were returned to the memorial
	Awards     []Award
}

var (
	markupRe = regexp.MustCompile(`\[/?[a-zA-Z]+(?:=[^\]]*)?\]`)
	awardRe  = regexp.MustCompile(`^(.+?) is awarded the (.+?): '(.*)' by (.+)$`)
)

const (
	memorialHeader = "In memoriam of our fallen soldiers:"
	medalsHeader   = "Medal Awards:"
	jelliesHeader  = "Royal Jelly Awards:"
)

// StripMarkup removes the game's [color=..], [bold] etc. tags.
func StripMarkup(s string) string { return markupRe.ReplaceAllString(s, "") }

// ParseEndText splits the round-end text into its sections. The order is
// fixed by the game: result, memorial, medals, jellies, supporter shoutouts.
func ParseEndText(text string) EndText {
	var out EndText
	section := ""
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(StripMarkup(raw))
		if line == "" {
			continue
		}
		switch line {
		case memorialHeader:
			section = "memorial"
			continue
		case medalsHeader:
			section = "medal"
			continue
		case jelliesHeader:
			section = "jelly"
			continue
		}
		if out.ResultText == "" && section == "" {
			out.ResultText = line
			continue
		}
		switch section {
		case "memorial":
			for _, name := range strings.Split(strings.TrimSuffix(line, "."), ", ") {
				if name = strings.TrimSpace(name); name != "" {
					out.Memorial = append(out.Memorial, name)
				}
			}
			section = "" // the list is a single line
		case "medal", "jelly":
			if m := awardRe.FindStringSubmatch(line); m != nil {
				out.Awards = append(out.Awards, Award{Kind: section, Receiver: m[1], Name: m[2], Citation: m[3], Giver: m[4]})
			} else {
				section = "" // anything else ends the awards list (e.g. shoutouts)
			}
		}
	}
	return out
}

// sideOverrides lists job IDs whose side cannot be told from the ID alone.
var sideOverrides = map[string]Side{
	"CMLiaison":             SideOther,
	"CMCorrespondent":       SideOther,
	"CMCombatCorrespondent": SideOther,
}

// SideOfJob derives the faction from a job prototype ID: from the synced job
// list when the job is known there, otherwise from the shape of the ID.
func SideOfJob(job string, lk *Lookups) Side {
	if lk != nil {
		if s, ok := lk.JobSides[job]; ok {
			return s
		}
	}
	if s, ok := sideOverrides[job]; ok {
		return s
	}
	switch {
	case job == "":
		return SideUnknown
	case strings.Contains(job, "Xeno"):
		return SideXeno
	case strings.Contains(job, "Survivor"):
		return SideSurvivor
	case strings.HasPrefix(job, "RMCWeYa"), strings.Contains(job, "PVE"), strings.HasSuffix(job, "Pve"):
		// Corporate staff, and PvE event roles (some are server-private
		// and never appear in the public job list).
		return SideOther
	default:
		return SideMarine
	}
}

// minorJobs are throwaway bodies that flood the roster; they are kept in the
// data but flagged so the site can hide them by default.
var minorJobs = map[string]bool{
	"CMXenoParasite":    true,
	"CMXenoLesserDrone": true,
	"CMXenoLarva":       true,
}

// XenoTag is the stable part of a xeno's name. The game builds the name as
// "{rank} {caste} ({prefix}-{number}-{postfix})": rank and caste change as
// the xeno grows, the number is drawn anew every round, and only the prefix
// and postfix are chosen by the player. Queens and kings carry no number and
// are named "({prefix}{postfix})", so the two parts cannot be told apart
// there; Key is therefore the two joined together.
// Source: Content.Shared/_RMC14/Xenonids/Name/SharedXenoNameSystem.cs
type XenoTag struct {
	Key   string // prefix and postfix joined, e.g. "SEV"
	Label string // "SE-###-V" when the split is known, otherwise the key
}

var (
	xenoNumbered = regexp.MustCompile(`\(([A-Z0-9]{1,3})-[0-9]{1,4}(?:-([A-Z0-9]{1,2}))?\)$`)
	xenoBare     = regexp.MustCompile(`\(([A-Z0-9]{1,5})\)$`)
)

// ParseXenoTag extracts the tag from a xeno's in-round name.
func ParseXenoTag(icName string) (XenoTag, bool) {
	if m := xenoNumbered.FindStringSubmatch(icName); m != nil {
		label := m[1] + "-###"
		if m[2] != "" {
			label += "-" + m[2]
		}
		return XenoTag{Key: m[1] + m[2], Label: label}, true
	}
	if m := xenoBare.FindStringSubmatch(icName); m != nil {
		return XenoTag{Key: m[1], Label: m[1]}, true
	}
	return XenoTag{}, false
}

// Participation is one character's part in a round.
type Participation struct {
	AccountGUID string
	Username    string
	ICName      string
	Xeno        *XenoTag // set for xenos whose name carries a tag; identifies them across rounds
	Jobs        []string // as recorded: current job first, then history; consecutive duplicates removed
	FinalJob    string
	Side        Side
	Observer    bool // ended the round as a ghost
	Minor       bool // parasite, lesser drone or larva
}

// Round is everything derived from one replay.
type Round struct {
	RoundID        int
	Server         string
	Gamemode       string
	Ship           string
	Planet         string
	Duration       time.Duration
	Outcome        Outcome
	Winner         Winner
	End            EndText
	Participations []Participation
	Spectators     int // accounts that only watched
}

// Derive computes a Round from the raw final metadata. lk may be nil.
func Derive(f *replay.Final, lk *Lookups) Round {
	r := Round{
		RoundID:  f.RoundID,
		Server:   f.ServerName,
		Gamemode: f.Gamemode,
		End:      ParseEndText(f.RoundEndText),
	}
	if len(f.Maps) > 0 {
		r.Ship = f.Maps[0]
	}
	if len(f.Maps) > 1 {
		r.Planet = f.Maps[1]
	}
	if d, err := replay.ParseTimeSpan(f.Duration); err == nil {
		r.Duration = d
	}
	r.Outcome, r.Winner = ClassifyOutcome(f.RoundEndText, lk)

	for _, p := range f.Players {
		// An observer entry with no job is someone who never took a body:
		// a pure spectator. Verified on real data: every job-less entry is
		// flagged observer.
		if len(p.JobPrototypes) == 0 && p.Observer {
			r.Spectators++
			continue
		}
		jobs := dedupeConsecutive(p.JobPrototypes)
		final := ""
		if len(jobs) > 0 {
			// The first entry is the body the player ended in; later entries
			// are the history (e.g. [Ravager, Parasite, Runner, Ravager]).
			// Verified against in-character names on real data.
			final = jobs[0]
		}
		side := SideOfJob(final, lk)
		var tag *XenoTag
		if side == SideXeno {
			if t, ok := ParseXenoTag(p.ICName); ok {
				tag = &t
			}
		}
		r.Participations = append(r.Participations, Participation{
			Xeno:        tag,
			AccountGUID: p.GUID,
			Username:    p.OOCName,
			ICName:      p.ICName,
			Jobs:        jobs,
			FinalJob:    final,
			Side:        side,
			Observer:    p.Observer,
			Minor:       minorJobs[final],
		})
	}
	return r
}

func dedupeConsecutive(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}
