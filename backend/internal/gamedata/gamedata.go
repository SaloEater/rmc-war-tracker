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
)

// DefaultRepo is the upstream game repository.
const DefaultRepo = "https://github.com/RMC-14/RMC-14"

// Job is one job prototype.
type Job struct {
	ID   string
	Name string // display name, e.g. "Squad Leader"
	Side string // marine | xeno | survivor | other
}

// OutcomeText is one round-end sentence and the result it stands for.
type OutcomeText struct {
	Key     string // localisation key, e.g. cm-distress-signal-majorxenovictory
	Outcome string // DistressSignalRuleResult name, e.g. MajorXenoVictory
	Text    string // the sentence with markup removed
}

// Data is everything read from one revision of the game repository.
type Data struct {
	Commit   string
	Jobs     []Job
	Outcomes []OutcomeText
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
			{"-C", dir, "sparse-checkout", "set", "--cone", RolesPath, LocalePath},
		}
		for _, s := range steps {
			if _, err := git(s...); err != nil {
				return "", err
			}
		}
	} else if _, err := git("-C", dir, "remote", "set-url", "origin", repoURL); err != nil {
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
	if err := loadJobs(filepath.Join(dir, filepath.FromSlash(RolesPath)), names, d); err != nil {
		return nil, err
	}
	d.Outcomes = outcomes(names)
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
	Type   string `yaml:"type"`
	ID     string `yaml:"id"`
	Name   string `yaml:"name"`
	Parent any    `yaml:"parent"` // a string or a list of strings
}

// sideOfFolder maps a folder under Roles/ to a faction. More specific
// prefixes come first.
var sideOfFolder = []struct{ prefix, side string }{
	{"Xeno", "xeno"},
	{"Jobs/Marine", "marine"},
	{"Jobs/Survivor", "survivor"},
	{"Jobs", "other"}, // corporate, press, event factions, PvE scenarios
}

func loadJobs(root string, names map[string]string, d *Data) error {
	type raw struct {
		name, parent, side string
	}
	all := map[string]raw{}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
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
		rel = filepath.ToSlash(rel)
		side := ""
		for _, s := range sideOfFolder {
			if rel == s.prefix || strings.HasPrefix(rel, s.prefix+"/") {
				side = s.side
				break
			}
		}
		for _, p := range protos {
			if p.Type != "job" || p.ID == "" {
				continue
			}
			parent := ""
			switch v := p.Parent.(type) {
			case string:
				parent = v
			case []any:
				if len(v) > 0 {
					parent, _ = v[0].(string)
				}
			}
			all[p.ID] = raw{name: p.Name, parent: parent, side: side}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("gamedata: reading roles: %w", err)
	}

	for id, r := range all {
		// A job without its own name or folder-derived side takes its
		// parent's (weapon variants of one role, for example).
		nameKey, side := r.name, r.side
		for p, hops := r.parent, 0; (nameKey == "" || side == "") && p != "" && hops < 16; hops++ {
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
			p = pr.parent
		}
		if side == "" {
			continue // abstract bases at the top of Roles/ that nobody plays
		}
		name := names[nameKey]
		if name == "" {
			continue // abstract base, or a job with no display name
		}
		d.Jobs = append(d.Jobs, Job{ID: id, Name: name, Side: side})
	}
	sort.Slice(d.Jobs, func(i, j int) bool { return d.Jobs[i].ID < d.Jobs[j].ID })
	return nil
}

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
