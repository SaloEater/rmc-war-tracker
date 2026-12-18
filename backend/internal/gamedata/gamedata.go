// Package gamedata reads lookup data straight from a checkout of the RMC-14
// repository: job IDs with their display names and factions, and the
// round-end sentences that identify each outcome. Keeping these in sync with
// the game means new jobs and reworded results are picked up without a code
// change.
package gamedata

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Paths inside the RMC-14 repository that hold everything we read.
const (
	RolesPath  = "Resources/Prototypes/_RMC14/Roles"
	LocalePath = "Resources/Locale/en-US/_RMC14"
	XenosPath  = "Resources/Prototypes/_RMC14/Entities/Mobs/Xeno"
)

// TierLeader is the tier given to the castes that rule a hive. The game
// files put them at tier 0, outside the evolution ladder.
const TierLeader = 4

// leaderJobs are the hive rulers.
var leaderJobs = map[string]bool{"CMXenoQueen": true, "RMCXenoKing": true}

// DefaultRepo is the upstream game repository.
const DefaultRepo = "https://github.com/RMC-14/RMC-14"

// Job is one job prototype.
type Job struct {
	ID   string
	Name string // display name, e.g. "Squad Leader"
	Side string // marine | xeno | survivor | other

	Department string // display name, e.g. "Medbay"; empty when the job is in none
	Authority  int    // chain-of-command level for marines; higher outranks lower
	// UnlockSeconds is the longest single playtime requirement of the job:
	// roughly how long someone must have played before they may take it.
	UnlockSeconds int
	Tier          int // xeno evolution tier 0-3, TierLeader for queen and king, -1 when unknown
}

// OutcomeText is one round-end sentence and the result it stands for.
type OutcomeText struct {
	Key     string // localisation key, e.g. cm-distress-signal-majorxenovictory
	Outcome string // DistressSignalRuleResult name, e.g. MajorXenoVictory
	Text    string // the sentence with markup removed
}

// XenoRank is a word the game puts in front of a xeno's name to show how
// long the player has played that caste, e.g. "Ancient".
type XenoRank struct {
	Key   string // localisation key, e.g. rmc-xeno-ancient or rmc-xeno-elder-parasite
	Word  string // "Ancient", "Veteran", ...
	Level int    // 0 lowest; higher means more playtime
}

// Data is everything read from one revision of the game repository.
type Data struct {
	Commit   string
	Jobs     []Job
	Outcomes []OutcomeText
	Ranks    []XenoRank
	Warnings []string // files that could not be read; the rest is still usable
}

// Fetch brings dir up to date with ref of the repository and returns the
// commit it now holds. It needs the git command. Only the two folders we read
// are downloaded (a few megabytes), not the whole game.
func Fetch(ctx context.Context, repoURL, ref, dir string) (string, error) {
	git := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(out))
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := exec.LookPath("git"); err != nil {
		return "", errors.New("gamedata: the git command is required to sync game data")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		steps := [][]string{
			{"-C", dir, "init", "-q"},
			{"-C", dir, "remote", "add", "origin", repoURL},
			{"-C", dir, "config", "remote.origin.promisor", "true"},
			{"-C", dir, "config", "remote.origin.partialclonefilter", "blob:none"},
		}
		for _, s := range steps {
			if _, err := git(s...); err != nil {
				return "", err
			}
		}
	} else if _, err := git("-C", dir, "remote", "set-url", "origin", repoURL); err != nil {
		return "", err
	}
	// Set on every run, so a checkout made by an older version picks up
	// folders added since.
	if _, err := git("-C", dir, "sparse-checkout", "set", "--cone", RolesPath, LocalePath, XenosPath); err != nil {
		return "", err
	}
	if _, err := git("-C", dir, "fetch", "-q", "--depth", "1", "--filter=blob:none", "origin", ref); err != nil {
		return "", err
	}
	if _, err := git("-C", dir, "checkout", "-q", "--force", "--detach", "FETCH_HEAD"); err != nil {
		return "", err
	}
	return git("-C", dir, "rev-parse", "HEAD")
}

// Load parses the game data from a checkout (or any folder with the same
// layout). It does not need git.
func Load(dir string) (*Data, error) {
	d := &Data{}
	names, err := loadLocale(filepath.Join(dir, filepath.FromSlash(LocalePath)), d)
	if err != nil {
		return nil, err
	}
	tiers, err := xenoTiers(filepath.Join(dir, filepath.FromSlash(XenosPath)), d)
	if err != nil {
		return nil, err
	}
	if err := loadJobs(filepath.Join(dir, filepath.FromSlash(RolesPath)), names, tiers, d); err != nil {
		return nil, err
	}
	d.Outcomes = outcomes(names)
	d.Ranks = xenoRanks(names)
	if len(d.Jobs) == 0 {
		return nil, errors.New("gamedata: no job prototypes found; is this an RMC-14 checkout?")
	}
	if len(d.Outcomes) == 0 {
		return nil, errors.New("gamedata: no round-end sentences found; the locale layout may have changed")
	}
	return d, nil
}

var bom = []byte("\xef\xbb\xbf")

// ftlLine matches a simple Fluent message: "key = value" at the start of a line.
var ftlLine = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]*)\s*=\s*(.*)$`)

// loadLocale reads every .ftl file under root into one key -> text map.
func loadLocale(root string, d *Data) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() || !strings.EqualFold(filepath.Ext(path), ".ftl") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		sc := bufio.NewScanner(bytes.NewReader(bytes.TrimPrefix(data, bom)))
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		for sc.Scan() {
			if m := ftlLine.FindStringSubmatch(sc.Text()); m != nil {
				out[m[1]] = strings.TrimSpace(m[2])
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("gamedata: reading locale: %w", err)
	}
	return out, nil
}

type prototype struct {
	Type      string   `yaml:"type"`
	ID        string   `yaml:"id"`
	Name      string   `yaml:"name"`
	Parent    any      `yaml:"parent"`               // a string or a list of strings
	Authority *int     `yaml:"marineAuthorityLevel"` // jobs
	Roles     []string `yaml:"roles"`                // departments
	// jobs: playtime needed in a role, a department or overall
	Requirements []struct {
		Time int `yaml:"time"`
	} `yaml:"requirements"`
	// entities
	Components []struct {
		Type string `yaml:"type"`
		Role string `yaml:"role"`
		Tier *int   `yaml:"tier"`
	} `yaml:"components"`
}

func firstParent(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case []any:
		if len(v) > 0 {
			s, _ := v[0].(string)
			return s
		}
	}
	return ""
}

// readPrototypes parses every .yml file under root, passing each prototype
// and its folder (relative to root, with forward slashes) to visit.
func readPrototypes(root string, d *Data, visit func(p prototype, folder string)) error {
	return filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() || !strings.EqualFold(filepath.Ext(path), ".yml") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		var protos []prototype
		if err := yaml.Unmarshal(bytes.TrimPrefix(data, bom), &protos); err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		for _, p := range protos {
			visit(p, filepath.ToSlash(rel))
		}
		return nil
	})
}

// xenoTiers maps a xeno job ID to its evolution tier. The tier sits on the
// caste's base entity and the job ID on the playable one that inherits it.
// A missing folder (an older checkout) yields no tiers, not an error.
func xenoTiers(root string, d *Data) (map[string]int, error) {
	type ent struct {
		parent, role string
		tier         *int
	}
	all := map[string]ent{}
	err := readPrototypes(root, d, func(p prototype, _ string) {
		if p.Type != "entity" || p.ID == "" {
			return
		}
		e := ent{parent: firstParent(p.Parent)}
		for _, c := range p.Components {
			if c.Type == "Xeno" {
				e.role, e.tier = c.Role, c.Tier
			}
		}
		all[p.ID] = e
	})
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]int{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("gamedata: reading xeno entities: %w", err)
	}
	out := map[string]int{}
	for _, e := range all {
		if e.role == "" {
			continue
		}
		tier, cur := e.tier, e
		for hops := 0; tier == nil && cur.parent != "" && hops < 16; hops++ {
			next, ok := all[cur.parent]
			if !ok {
				break
			}
			cur, tier = next, next.tier
		}
		if tier != nil {
			out[e.role] = *tier
		}
	}
	return out, nil
}

// sideOfFolder maps a folder under Roles/ to a faction. More specific
// prefixes come first.
var sideOfFolder = []struct{ prefix, side string }{
	{"Xeno", "xeno"},
	{"Jobs/Marine", "marine"},
	{"Jobs/Survivor", "survivor"},
	{"Jobs", "other"}, // corporate, press, event factions, PvE scenarios
}

func loadJobs(root string, names map[string]string, tiers map[string]int, d *Data) error {
	type raw struct {
		name, parent, side string
		authority          *int
		unlock             *int // nil when the job lists no requirements of its own
	}
	all := map[string]raw{}
	// A job can sit in several departments (the chief medical officer is in
	// Command and Medbay). The more specific one is kept: any over Command.
	dept := map[string]string{}
	err := readPrototypes(root, d, func(p prototype, folder string) {
		switch {
		case p.Type == "department":
			name := names[p.Name]
			if name == "" {
				return
			}
			for _, job := range p.Roles {
				if cur, ok := dept[job]; !ok || cur == commandDepartment {
					dept[job] = name
				}
			}
		case p.Type == "job" && p.ID != "":
			side := ""
			for _, s := range sideOfFolder {
				if folder == s.prefix || strings.HasPrefix(folder, s.prefix+"/") {
					side = s.side
					break
				}
			}
			r := raw{name: p.Name, parent: firstParent(p.Parent), side: side, authority: p.Authority}
			if p.Requirements != nil {
				longest := 0
				for _, req := range p.Requirements {
					longest = max(longest, req.Time)
				}
				r.unlock = &longest
			}
			all[p.ID] = r
		}
	})
	if err != nil {
		return fmt.Errorf("gamedata: reading roles: %w", err)
	}

	for id, r := range all {
		// A job without its own name, side or authority takes its parent's
		// (weapon variants of one role, for example).
		nameKey, side, authority, unlock := r.name, r.side, r.authority, r.unlock
		for p, hops := r.parent, 0; (nameKey == "" || side == "" || authority == nil || unlock == nil) && p != "" && hops < 16; hops++ {
			pr, ok := all[p]
			if !ok {
				break
			}
			if nameKey == "" {
				nameKey = pr.name
			}
			if side == "" {
				side = pr.side
			}
			if authority == nil {
				authority = pr.authority
			}
			if unlock == nil {
				unlock = pr.unlock
			}
			p = pr.parent
		}
		if side == "" {
			continue // abstract bases at the top of Roles/ that nobody plays
		}
		name := names[nameKey]
		if name == "" {
			continue // abstract base, or a job with no display name
		}
		j := Job{ID: id, Name: name, Side: side, Department: dept[id], Tier: -1}
		if authority != nil {
			j.Authority = *authority
		}
		if unlock != nil {
			j.UnlockSeconds = *unlock
		}
		if side == "xeno" {
			j.Department = "" // the single "Xenonid" department says nothing
			if t, ok := tiers[id]; ok {
				j.Tier = t
			}
			if leaderJobs[id] {
				j.Tier = TierLeader
			}
		}
		d.Jobs = append(d.Jobs, j)
	}
	sort.Slice(d.Jobs, func(i, j int) bool { return d.Jobs[i].ID < d.Jobs[j].ID })
	return nil
}

// commandDepartment is the display name of the department that also lists
// the heads of the others.
const commandDepartment = "Command"

var (
	outcomeKey = regexp.MustCompile(`^(?:cm|rmc)-distress-signal-(majormarinevictory|minormarinevictory|majorxenovictory|minorxenovictory|alldied|selfdestruct|none)(?:-timeout)?$`)
	markup     = regexp.MustCompile(`\[/?[a-zA-Z]+(?:=[^\]]*)?\]`)
)

var outcomeNames = map[string]string{
	"majormarinevictory": "MajorMarineVictory",
	"minormarinevictory": "MinorMarineVictory",
	"majorxenovictory":   "MajorXenoVictory",
	"minorxenovictory":   "MinorXenoVictory",
	"alldied":            "AllDied",
	"selfdestruct":       "SelfDestruct",
	"none":               "None",
}

func outcomes(names map[string]string) []OutcomeText {
	var out []OutcomeText
	for key, text := range names {
		m := outcomeKey.FindStringSubmatch(key)
		if m == nil {
			continue
		}
		text = strings.TrimSpace(markup.ReplaceAllString(text, ""))
		if len(text) < 20 {
			continue // too short to identify a result safely
		}
		out = append(out, OutcomeText{Key: key, Outcome: outcomeNames[m[1]], Text: text})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// rankLevels orders the rank steps. The steps are fixed in the game's code
// (XenoRankNamesComponent); the words shown for each step, which differ for
// parasites, larvae and kings, come from the locale keys named after them.
var rankLevels = map[string]int{"young": 1, "mature": 2, "elder": 3, "ancient": 4, "prime": 5, "apex": 6}

var rankKey = regexp.MustCompile(`^rmc-xeno-(young|mature|elder|ancient|prime|apex)(?:-[a-z]+)?$`)

// immatureKey marks a queen that has not finished maturing; it ranks lowest.
const immatureKey = "rmc-xeno-immature-prefix"

func xenoRanks(names map[string]string) []XenoRank {
	var out []XenoRank
	for key, text := range names {
		level := 0
		if m := rankKey.FindStringSubmatch(key); m != nil {
			level = rankLevels[m[1]]
		} else if key != immatureKey {
			continue
		}
		// The text is "Ancient {$baseName}"; the word is what precedes the name.
		word, _, ok := strings.Cut(text, "{")
		if word = strings.TrimSpace(word); !ok || word == "" || strings.Contains(word, " ") {
			continue
		}
		out = append(out, XenoRank{Key: key, Word: word, Level: level})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
