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
		{"CMLiaison", "Corporate Liaison", "other"},
		{"CMRifleman", "Rifleman", "marine"},
		{"CMRiflemanShotgun", "Rifleman", "marine"}, // name inherited from its parent
		{"CMSurvivor", "Survivor", "survivor"},
		{"CMXenoRavager", "Ravager", "xeno"},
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
