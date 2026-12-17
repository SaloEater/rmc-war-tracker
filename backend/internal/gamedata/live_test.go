package gamedata

import (
	"context"
	"os"
	"testing"
)

// TestLiveFetch downloads from the real repository. It only runs when
// GAMEDATA_LIVE=1, because it needs git and network access.
func TestLiveFetch(t *testing.T) {
	if os.Getenv("GAMEDATA_LIVE") != "1" {
		t.Skip("GAMEDATA_LIVE not set")
	}
	dir := t.TempDir()
	commit, err := Fetch(context.Background(), DefaultRepo, "master", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(commit) != 40 {
		t.Fatalf("commit = %q", commit)
	}
	// A second fetch into the same folder must work (the periodic case).
	if _, err := Fetch(context.Background(), DefaultRepo, "master", dir); err != nil {
		t.Fatalf("refetch: %v", err)
	}
	d, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("commit %s: %d jobs, %d outcome sentences, %d warnings", commit[:8], len(d.Jobs), len(d.Outcomes), len(d.Warnings))
	for _, w := range d.Warnings {
		t.Log("warning:", w)
	}
	bySide := map[string]int{}
	byID := map[string]Job{}
	for _, j := range d.Jobs {
		bySide[j.Side]++
		byID[j.ID] = j
	}
	t.Log(bySide)
	for _, id := range []string{"CMRifleman", "CMXenoRavager", "RMCXenoKing", "CMLiaison", "RMCSurvivorShivasEngineer", "RMCWeYaExecutiveBodyguard", "CMXenoParasite"} {
		t.Logf("%s -> %+v", id, byID[id])
	}
	for _, o := range d.Outcomes {
		t.Logf("%s (%s): %.60s", o.Outcome, o.Key, o.Text)
	}
	if byID["CMRifleman"].Side != "marine" || byID["CMXenoRavager"].Side != "xeno" || len(d.Outcomes) < 7 {
		t.Error("live data does not look right")
	}
}
