package process

import (
	"os"
	"reflect"
	"testing"
	"time"

	"wartracker/internal/replay"
)

func TestClassifyOutcome(t *testing.T) {
	// Sentences copied from distress-signal-preset.ftl.
	cases := []struct {
		text    string
		outcome Outcome
		winner  Winner
	}{
		{"[color=green]The last of the xenonids were purged. It’s safe to breathe again... for now.[/color]", MajorMarineVictory, WinnerMarine},
		{"[color=green]With the queen eliminated, the xenonid hive collapses. For now, the area is safe.[/color]", MajorMarineVictory, WinnerMarine},
		{"[color=green]The queen has been eliminated, and with her, the hive's coordination falters. The few remaining xenonids pose little threat, but the war is not over.[/color]", MinorMarineVictory, WinnerMarine},
		{"[color=purple]With no prey left to hunt, the xenonids roam freely.[/color]", MajorXenoVictory, WinnerXeno},
		{"[color=purple]The xenonids hijacked the metal bird, forcing their way into the metal hive to seek the rest of the hosts.[/color] [color=green]However, the marines fought back, eliminating the threat in orbit.[/color]", MinorXenoVictory, WinnerXeno},
		{"[color=purple]The xenonids hijacked the metal bird and entered the metal hive, igniting a brutal battle in the sky.[/color] [color=yellow]All hands were lost.[/color]", MinorXenoVictory, WinnerXeno},
		{"[color=yellow]Neither marines nor xenonids survived the carnage.[/color]", AllDied, WinnerDraw},
		{"[color=yellow]The ship was scuttled by emergency reactor overload.[/color]", SelfDestruct, WinnerDraw},
		{"[color=yellow]ARES 3.2 Log Error: Operation records are missing or corrupted.[/color]", NoResult, WinnerUnknown},
		{"[color=lightskyblue]come on out and dance with me[/color]", Unclassified, WinnerUnknown},
		{"", Unclassified, WinnerUnknown},
	}
	for _, c := range cases {
		o, w := ClassifyOutcome(c.text, nil)
		if o != c.outcome || w != c.winner {
			t.Errorf("%.50q: got %s/%s, want %s/%s", c.text, o, w, c.outcome, c.winner)
		}
	}
}

func TestSideOfJob(t *testing.T) {
	cases := map[string]Side{
		"CMRifleman":                SideMarine,
		"CMExecutiveOfficer":        SideMarine,
		"CMXenoQueen":               SideXeno,
		"RMCXenoKing":               SideXeno,
		"CMSurvivor":                SideSurvivor,
		"RMCSurvivorShivasEngineer": SideSurvivor,
		"CMLiaison":                 SideOther,
		"RMCWeYaExecutiveBodyguard": SideOther,
		"CMCombatCorrespondent":     SideOther,
		"":                          SideUnknown,
	}
	for job, want := range cases {
		if got := SideOfJob(job, nil); got != want {
			t.Errorf("SideOfJob(%q) = %s, want %s", job, got, want)
		}
	}
}

func loadRound(t *testing.T) Round {
	t.Helper()
	data, err := os.ReadFile("../replay/testdata/final.yml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := replay.ParseFinal(data)
	if err != nil {
		t.Fatal(err)
	}
	return Derive(f, nil)
}

func TestDeriveRound(t *testing.T) {
	r := loadRound(t)
	if r.RoundID != 4242 || r.Server != "alamo" || r.Ship != "Almayer" || r.Planet != "Shivas Snowball" {
		t.Errorf("header wrong: %+v", r)
	}
	if r.Outcome != MajorXenoVictory || r.Winner != WinnerXeno {
		t.Errorf("outcome = %s/%s", r.Outcome, r.Winner)
	}
	if want := 2*time.Hour + 11*time.Minute + 16*time.Second; r.Duration.Truncate(time.Second) != want {
		t.Errorf("duration = %v", r.Duration)
	}
	if r.Spectators != 1 {
		t.Errorf("spectators = %d, want 1 (the job-less observer)", r.Spectators)
	}
	if len(r.Participations) != 6 {
		t.Fatalf("participations = %d, want 6", len(r.Participations))
	}
	by := map[string]Participation{}
	for _, p := range r.Participations {
		by[p.ICName] = p
	}
	if _, ok := by["Mira Okafor"]; ok {
		t.Error("pure spectator must not be on the roster")
	}
	rav := by["Ravager (ZYZ-315)"]
	if rav.FinalJob != "CMXenoRavager" || rav.Side != SideXeno || rav.Minor {
		t.Errorf("ravager = %+v", rav)
	}
	if want := []string{"CMXenoRavager", "CMXenoParasite", "CMXenoRunner", "CMXenoRavager"}; !reflect.DeepEqual(rav.Jobs, want) {
		t.Errorf("ravager jobs = %v", rav.Jobs)
	}
	para := by["Fledgling Child (RA-506-T)"]
	if !para.Minor || !reflect.DeepEqual(para.Jobs, []string{"CMXenoParasite"}) {
		t.Errorf("parasite = %+v", para)
	}
	ghost := by["Tomas Reyes"]
	if !ghost.Observer || ghost.Side != SideMarine || ghost.FinalJob != "CMRifleman" {
		t.Errorf("marine who ended as a ghost = %+v", ghost)
	}
	if by["Lena Brandt"].Side != SideSurvivor {
		t.Errorf("survivor side = %s", by["Lena Brandt"].Side)
	}
}

func TestParseEndText(t *testing.T) {
	e := loadRound(t).End
	if want := "With no prey left to hunt, the xenonids roam freely. The intruders are gone. They have scattered, been slain, or have fled, leaving the hive unchallenged."; e.ResultText != want {
		t.Errorf("result text = %q", e.ResultText)
	}
	if want := []string{"Tomas Reyes", "Private Sam Whitlock"}; !reflect.DeepEqual(e.Memorial, want) {
		t.Errorf("memorial = %v", e.Memorial)
	}
	want := []Award{
		{Kind: "medal", Receiver: "Sergeant Jane Holloway", Name: "Bronze Heart", Citation: "Held the line at the LZ, and didn't flinch", Giver: "Captain Ivo Marsh"},
		{Kind: "jelly", Receiver: "Ravager (ZYZ-315)", Name: "Royal jelly of slaughter", Citation: "Many hosts fell to this daughter", Giver: "Apex Queen (ARG)"},
	}
	if !reflect.DeepEqual(e.Awards, want) {
		t.Errorf("awards = %+v", e.Awards)
	}
}

func TestParseEndTextMinimal(t *testing.T) {
	e := ParseEndText("\n[color=green]The last of the xenonids were purged.[/color]\n\n\n[bold]Operation funded by [color=green]x[/color]![/bold]\n")
	if e.ResultText != "The last of the xenonids were purged." || len(e.Memorial) != 0 || len(e.Awards) != 0 {
		t.Errorf("unexpected: %+v", e)
	}
	if e := ParseEndText(""); e.ResultText != "" {
		t.Errorf("empty text gave %+v", e)
	}
}

func TestLookupsTakePrecedence(t *testing.T) {
	lk := &Lookups{
		JobSides: map[string]Side{"CMSomeNewCorporateJob": SideOther, "RMCQueenMother": SideXeno},
		Outcomes: []OutcomeSentence{{Text: "A brand new sentence for a marine win.", Outcome: MajorMarineVictory}},
	}
	if got := SideOfJob("CMSomeNewCorporateJob", lk); got != SideOther {
		t.Errorf("synced side not used: %s", got)
	}
	if got := SideOfJob("RMCQueenMother", lk); got != SideXeno {
		t.Errorf("synced side not used: %s", got)
	}
	if got := SideOfJob("CMXenoRunner", lk); got != SideXeno {
		t.Errorf("unknown job should fall back to the ID rules: %s", got)
	}
	if got := SideOfJob("RMCPVEBlackOpsMedic", nil); got != SideOther {
		t.Errorf("PvE event role should not count as a marine: %s", got)
	}
	o, w := ClassifyOutcome("[color=red]A brand new sentence[/color] for a marine win.\nMedal Awards:", lk)
	if o != MajorMarineVictory || w != WinnerMarine {
		t.Errorf("synced sentence not used: %s %s", o, w)
	}
	o, w = ClassifyOutcome("With no prey left to hunt, the xenonids roam freely.", lk)
	if o != MajorXenoVictory || w != WinnerXeno {
		t.Errorf("built-in fragments should still apply: %s %s", o, w)
	}
}

func TestParseXenoTag(t *testing.T) {
	cases := []struct{ name, key, label string }{
		{"Elder Drone (SE-421-V)", "SEV", "SE-###-V"},
		{"Young Defender (OA-493)", "OA", "OA-###"},
		{"Ravager (ZYZ-315)", "ZYZ", "ZYZ-###"},
		{"Veteran Child (DA-110-VE)", "DAVE", "DA-###-VE"},
		{"Young Warrior (KI-509-W1)", "KIW1", "KI-###-W1"}, // postfixes may hold a digit
		{"Young Warrior (Q-674)", "Q", "Q-###"},
		{"Ancient Lurker (XR-2)", "XR", "XR-###"},
		{"Apex Queen (TIBS)", "TIBS", "TIBS"}, // no number: prefix and postfix run together
		{"King (XX)", "XX", "XX"},
		{"Prime Grinch (EKAJ)", "EKAJ", "EKAJ"},
	}
	for _, c := range cases {
		tag, ok := ParseXenoTag(c.name)
		if !ok || tag.Key != c.key || tag.Label != c.label {
			t.Errorf("%q = %+v %v, want %s / %s", c.name, tag, ok, c.key, c.label)
		}
	}
	// A queen and a numbered caste of the same player share one key.
	q, _ := ParseXenoTag("Ancient Queen (TIBS)")
	n, _ := ParseXenoTag("Young Despoiler (TI-1-BS)")
	if q.Key != n.Key {
		t.Errorf("queen key %q != numbered key %q", q.Key, n.Key)
	}
	for _, name := range []string{"Jane Holloway", "David 'Dig' Diggle", "Queen", "Odd (lower-12)", ""} {
		if _, ok := ParseXenoTag(name); ok {
			t.Errorf("%q should not parse as a xeno tag", name)
		}
	}
}
