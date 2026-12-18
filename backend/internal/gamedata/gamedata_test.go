package gamedata

import (
	"reflect"
	"testing"
)

func TestLoad(t *testing.T) {
	d, err := Load("testdata/repo")
	if err != nil {
		t.Fatal(err)
	}
	wantJobs := []Job{
		{ID: "CMLiaison", Name: "Corporate Liaison", Side: "other", Department: "Command", Tier: -1},
		// In Command and Marines: the more specific department wins.
		{ID: "CMRifleman", Name: "Rifleman", Side: "marine", Department: "Marines", Authority: 1, UnlockSeconds: 36000, Tier: -1},
		// Name and authority inherited from its parent.
		{ID: "CMRiflemanShotgun", Name: "Rifleman", Side: "marine", Department: "Marines", Authority: 1, UnlockSeconds: 36000, Tier: -1},
		{ID: "CMSurvivor", Name: "Survivor", Side: "survivor", Tier: -1},
		// Tier read from the base entity the playable one inherits.
		{ID: "CMXenoRavager", Name: "Ravager", Side: "xeno", Tier: 3},
	}
	// Left out: the abstract base (no folder side), the job whose name key
	// has no text, and non-job prototypes.
	if !reflect.DeepEqual(d.Jobs, wantJobs) {
		t.Errorf("jobs = %+v", d.Jobs)
	}
	wantOutcomes := []OutcomeText{
		{"cm-distress-signal-majormarinevictory", "MajorMarineVictory", "The last of the xenonids were purged. It is safe again."},
		{"cm-distress-signal-majorxenovictory", "MajorXenoVictory", "With no prey left to hunt, the xenonids roam freely."},
		{"rmc-distress-signal-minorxenovictory-timeout", "MinorXenoVictory", "The xenonids hijacked the metal bird and entered the metal hive."},
	}
	if !reflect.DeepEqual(d.Outcomes, wantOutcomes) {
		t.Errorf("outcomes = %+v", d.Outcomes)
	}
	wantRanks := []XenoRank{
		{"rmc-xeno-ancient", "Ancient", 4},
		{"rmc-xeno-elder-parasite", "Veteran", 3},
		{"rmc-xeno-immature-prefix", "Immature", 0},
		{"rmc-xeno-young", "Young", 1},
	}
	if !reflect.DeepEqual(d.Ranks, wantRanks) {
		t.Errorf("ranks = %+v", d.Ranks)
	}
	// One unreadable file is reported but does not stop the load.
	if len(d.Warnings) != 1 {
		t.Errorf("warnings = %v", d.Warnings)
	}
}

func TestLoadRejectsOtherFolders(t *testing.T) {
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("an empty folder should be an error, not empty data")
	}
}
