// Package replay models the metadata files found inside an SS14 replay zip.
//
// There is no formal schema. The field set is defined by the engine
// (RobustToolbox ReplayConstants.cs) plus RMC-14's own additions in
// Content.Server/GameTicking/GameTicker.Replays.cs.
package replay

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Paths of the metadata files inside a replay zip.
const (
	FinalPath = "_replay/replay_final.yml"
	StartPath = "_replay/replay.yml"
)

// Final is _replay/replay_final.yml, written when the round ends.
type Final struct {
	RoundID          int      `yaml:"roundId"`
	ServerID         string   `yaml:"server_id"`
	ServerName       string   `yaml:"server_name"`
	Gamemode         string   `yaml:"gamemode"`
	Maps             []string `yaml:"maps"` // ship first, then planet
	Players          []Player `yaml:"roundEndPlayers"`
	RoundEndText     string   `yaml:"roundEndText"`
	Duration         string   `yaml:"duration"` // .NET TimeSpan
	EndTime          string   `yaml:"endTime"`
	EndTick          int64    `yaml:"endTick"`
	FileCount        int64    `yaml:"fileCount"`
	Size             int64    `yaml:"size"`
	UncompressedSize int64    `yaml:"uncompressedSize"`
}

// Player is one entry of roundEndPlayers: one character ("mind") that an
// account controlled during the round. An account can have many.
type Player struct {
	OOCName         string   `yaml:"playerOOCName"`
	ICName          string   `yaml:"playerICName"`
	GUID            string   `yaml:"playerGuid"`
	JobPrototypes   []string `yaml:"jobPrototypes"`
	AntagPrototypes []string `yaml:"antagPrototypes"`
	Antag           bool     `yaml:"antag"`
	Observer        bool     `yaml:"observer"`
}

// Start is _replay/replay.yml, written when recording begins.
type Start struct {
	Time          string `yaml:"time"` // "12/16/2026 22:57:52", UTC
	EngineVersion string `yaml:"engineVersion"`
	ForkID        string `yaml:"buildForkId"`
	ForkVersion   string `yaml:"buildForkVersion"`
}

// ParseFinal decodes replay_final.yml.
func ParseFinal(data []byte) (*Final, error) {
	var f Final
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("replay: parsing final metadata: %w", err)
	}
	if f.RoundID == 0 && len(f.Maps) == 0 {
		return nil, fmt.Errorf("replay: final metadata has neither roundId nor maps")
	}
	return &f, nil
}

// ParseStart decodes replay.yml.
func ParseStart(data []byte) (*Start, error) {
	var s Start
	if err := yaml.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("replay: parsing start metadata: %w", err)
	}
	return &s, nil
}

// StartedAt parses the recording start time (UTC).
func (s *Start) StartedAt() (time.Time, error) {
	return time.ParseInLocation("01/02/2006 15:04:05", s.Time, time.UTC)
}

// ParseTimeSpan parses a .NET TimeSpan of the form [d.]hh:mm:ss[.fffffff].
func ParseTimeSpan(s string) (time.Duration, error) {
	orig := s
	var days int64
	// A day prefix is separated by '.', and appears before the first ':'.
	if colon := strings.IndexByte(s, ':'); colon >= 0 {
		if dot := strings.IndexByte(s[:colon], '.'); dot >= 0 {
			d, err := strconv.ParseInt(s[:dot], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("replay: bad TimeSpan %q", orig)
			}
			days, s = d, s[dot+1:]
		}
	}
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, fmt.Errorf("replay: bad TimeSpan %q", orig)
	}
	h, err1 := strconv.ParseInt(parts[0], 10, 64)
	m, err2 := strconv.ParseInt(parts[1], 10, 64)
	sec, err3 := strconv.ParseFloat(parts[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, fmt.Errorf("replay: bad TimeSpan %q", orig)
	}
	return time.Duration(days)*24*time.Hour + time.Duration(h)*time.Hour +
		time.Duration(m)*time.Minute + time.Duration(sec*float64(time.Second)), nil
}
