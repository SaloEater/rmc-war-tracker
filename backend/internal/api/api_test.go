package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"wartracker/internal/api"
	"wartracker/internal/gamedata"
	"wartracker/internal/store"
)

// These tests need a scratch Postgres database. They wipe it, so they only
// run when TEST_DATABASE_URL is set explicitly.
func setup(t *testing.T) (*store.Store, *httptest.Server, string) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	conn.Close(ctx)

	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("second migrate should be a no-op: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer((&api.Server{Store: st, Log: log, AllowOrigin: "*"}).Handler())
	t.Cleanup(srv.Close)
	return st, srv, dsn
}

func seed(t *testing.T, st *store.Store) int64 {
	t.Helper()
	final, err := os.ReadFile("../replay/testdata/final.yml")
	if err != nil {
		t.Fatal(err)
	}
	start, err := os.ReadFile("../replay/testdata/start.yml")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := st.SaveRaw(ctx, store.RawReplay{
		URL: "https://example.test/replays/alamo/2026/12/16/2026_12_16-22_57-round_4242.zip", Server: "alamo-folder",
		RoundID: 4242, FileStartedAt: time.Date(2026, 12, 16, 22, 57, 0, 0, time.UTC),
		FinalYAML: string(final), StartYAML: string(start), ArchiveSize: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Process(ctx, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func get(t *testing.T, url string, wantStatus int, into any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("GET %s: status %d, want %d: %s", url, resp.StatusCode, wantStatus, body)
	}
	if into != nil {
		if err := json.Unmarshal(body, into); err != nil {
			t.Fatalf("GET %s: %v: %s", url, err, body)
		}
	}
}

func TestAPI(t *testing.T) {
	st, srv, dsn := setup(t)
	ctx := context.Background()
	id := seed(t, st)
	// Processing twice must not duplicate anything.
	if err := st.Process(ctx, id); err != nil {
		t.Fatal(err)
	}

	var health store.Totals
	get(t, srv.URL+"/api/health", 200, &health)
	if health.RawReplays != 1 || health.Rounds != 1 || health.Accounts != 5 || health.Characters != 6 {
		t.Errorf("totals = %+v", health)
	}

	var list struct {
		Total  int
		Rounds []store.RoundSummary
	}
	get(t, srv.URL+"/api/rounds", 200, &list)
	if list.Total != 1 || len(list.Rounds) != 1 {
		t.Fatalf("rounds = %+v", list)
	}
	r := list.Rounds[0]
	if r.Server != "alamo" || r.RoundID != 4242 || r.Planet != "Shivas Snowball" || r.Winner != "xeno" ||
		r.Outcome != "MajorXenoVictory" || r.DurationSeconds != 7876 || r.MarinePlayers != 2 || r.XenoPlayers != 2 {
		t.Errorf("round = %+v", r)
	}
	if !r.StartedAt.Equal(time.Date(2026, 12, 16, 22, 57, 52, 0, time.UTC)) {
		t.Errorf("started at %v: should come from replay.yml, to the second", r.StartedAt)
	}
	get(t, srv.URL+"/api/rounds?winner=marine", 200, &list)
	if list.Total != 0 || len(list.Rounds) != 0 {
		t.Errorf("winner filter: %+v", list)
	}
	get(t, srv.URL+"/api/rounds?planet=Shivas%20Snowball&winner=xeno&server=alamo&outcome=MajorXenoVictory", 200, &list)
	if list.Total != 1 {
		t.Errorf("combined filter total = %d", list.Total)
	}
	get(t, srv.URL+"/api/rounds?limit=abc", 400, nil)

	var detail store.RoundDetail
	get(t, srv.URL+"/api/rounds/alamo/4242", 200, &detail)
	if len(detail.Roster) != 6 || detail.Spectators != 1 || len(detail.Awards) != 2 || len(detail.Memorial) != 2 {
		t.Fatalf("detail = %+v", detail)
	}
	// Names in awards and on the memorial link to character pages: with a
	// rank in front ("Sergeant Jane Holloway"), as a xeno name, or plain.
	// "Captain Ivo Marsh" and "Private Sam Whitlock" were not in the round.
	for _, a := range detail.Awards {
		wantGiver := a.Kind == "jelly"
		if a.ReceiverID == 0 || (a.GiverID != 0) != wantGiver || a.GiverID == a.ReceiverID {
			t.Errorf("award links = %+v", a)
		}
	}
	if m := detail.Memorial; m[0].Name != "Tomas Reyes" || m[0].CharacterID == 0 || m[1].CharacterID != 0 {
		t.Errorf("memorial links = %+v", m)
	}
	if !strings.HasPrefix(detail.ResultText, "With no prey left to hunt") {
		t.Errorf("result text = %q", detail.ResultText)
	}
	var janeID, ravagerID int64
	for _, e := range detail.Roster {
		switch e.Name {
		case "Jane Holloway":
			janeID = e.CharacterID
			if e.Side != "marine" || e.Job != "CMSquadLeader" {
				t.Errorf("jane = %+v", e)
			}
		case "Ravager (ZYZ-315)":
			ravagerID = e.CharacterID
		}
	}
	if janeID == 0 || ravagerID == 0 {
		t.Fatalf("roster missing characters: %+v", detail.Roster)
	}
	get(t, srv.URL+"/api/rounds/alamo/1", 404, nil)
	get(t, srv.URL+"/api/rounds/alamo/xyz", 400, nil)

	var planets struct{ Planets []store.PlanetStats }
	get(t, srv.URL+"/api/planets", 200, &planets)
	if len(planets.Planets) != 1 || planets.Planets[0].XenoWins != 1 || planets.Planets[0].MarineWins != 0 || planets.Planets[0].Rounds != 1 {
		t.Errorf("planets = %+v", planets)
	}

	var daily struct{ Days []store.DailyStats }
	get(t, srv.URL+"/api/stats/daily", 200, &daily)

	// "Current" counts from the end of the last siege; "total" counts everything.
	var camp struct {
		Since     *time.Time
		LastSiege *store.Siege
	}
	get(t, srv.URL+"/api/campaign", 200, &camp)
	if camp.Since != nil || camp.LastSiege != nil {
		t.Errorf("campaign before any siege = %+v", camp)
	}
	end := time.Now().Add(-time.Hour)
	if err := st.RecordSiege(ctx, store.Siege{Planet: "Solaris Ridge", StartedAt: end.Add(-48 * time.Hour), EndedAt: end, Winner: "xeno"}); err != nil {
		t.Fatal(err)
	}
	// A siege that has not ended yet does not start a new period.
	if err := st.RecordSiege(ctx, store.Siege{Planet: "Trijent Dam", StartedAt: end, EndedAt: end.Add(72 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	get(t, srv.URL+"/api/campaign", 200, &camp)
	if camp.Since == nil || camp.LastSiege == nil || camp.LastSiege.Planet != "Solaris Ridge" {
		t.Errorf("campaign after a siege = %+v", camp)
	}
	var scoped struct{ Planets []store.PlanetStats }
	get(t, srv.URL+"/api/planets", 200, &scoped)
	if len(scoped.Planets) != 0 {
		t.Errorf("current planets after a siege = %+v", scoped.Planets)
	}
	get(t, srv.URL+"/api/planets?scope=total", 200, &scoped)
	if len(scoped.Planets) == 0 {
		t.Error("total planets should still count old rounds")
	}
	var scopedDaily struct{ Days []store.DailyStats }
	get(t, srv.URL+"/api/stats/daily?scope=current", 200, &scopedDaily)
	if len(scopedDaily.Days) != 0 {
		t.Errorf("current daily after a siege = %+v", scopedDaily.Days)
	}
	get(t, srv.URL+"/api/planets?scope=week", 400, nil)
	if len(daily.Days) != 1 || daily.Days[0].Day != "2026-12-16" || daily.Days[0].XenoWins != 1 {
		t.Errorf("daily = %+v", daily)
	}

	var hits struct{ Characters []store.CharacterHit }
	get(t, srv.URL+"/api/characters?q=jane", 200, &hits)
	if len(hits.Characters) != 1 || hits.Characters[0].ID != janeID {
		t.Errorf("search = %+v", hits)
	}
	get(t, srv.URL+"/api/characters?q=fledg", 200, &hits)
	if len(hits.Characters) != 0 {
		t.Errorf("parasites should not be searchable: %+v", hits)
	}
	get(t, srv.URL+"/api/characters?q=%25%25", 200, &hits)
	if len(hits.Characters) != 0 {
		t.Errorf("wildcards must be escaped: %+v", hits)
	}
	get(t, srv.URL+"/api/characters?q=j", 400, nil)

	var jane store.CharacterDetail
	get(t, srv.URL+"/api/characters/"+itoa(janeID), 200, &jane)
	if jane.Name != "Jane Holloway" || len(jane.Rounds) != 1 || jane.Rounds[0].Won == nil || *jane.Rounds[0].Won {
		t.Errorf("jane = %+v", jane)
	}
	if len(jane.Awards) != 1 || jane.Awards[0].Name != "Bronze Heart" {
		t.Errorf("jane's medal (listed with a rank prefix) not matched: %+v", jane.Awards)
	}
	var rav store.CharacterDetail
	get(t, srv.URL+"/api/characters/"+itoa(ravagerID), 200, &rav)
	if rav.Rounds[0].Won == nil || !*rav.Rounds[0].Won || len(rav.Awards) != 1 || rav.Awards[0].Kind != "jelly" {
		t.Errorf("ravager = %+v", rav)
	}
	get(t, srv.URL+"/api/characters/999999", 404, nil)

	// A player who opts out disappears from search and character pages and
	// is masked on rosters, but still counts toward the side totals.
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `UPDATE accounts SET hidden = TRUE WHERE username = 'alice'`); err != nil {
		t.Fatal(err)
	}
	get(t, srv.URL+"/api/characters/"+itoa(janeID), 404, nil)
	get(t, srv.URL+"/api/characters?q=jane", 200, &hits)
	if len(hits.Characters) != 0 {
		t.Errorf("hidden character still searchable: %+v", hits)
	}
	detail = store.RoundDetail{} // fresh value: omitted JSON fields would keep stale data
	get(t, srv.URL+"/api/rounds/alamo/4242", 200, &detail)
	masked := 0
	for _, e := range detail.Roster {
		if e.Name == "Jane Holloway" {
			t.Error("hidden character name leaked on the roster")
		}
		if e.Hidden && e.Name == store.HiddenName && e.CharacterID == 0 {
			masked++
		}
	}
	if masked != 1 || len(detail.Roster) != 6 || detail.MarinePlayers != 2 {
		t.Errorf("masked=%d roster=%d marines=%d", masked, len(detail.Roster), detail.MarinePlayers)
	}

	// Reprocessing keeps the opt-out.
	if err := st.Process(ctx, id); err != nil {
		t.Fatal(err)
	}
	get(t, srv.URL+"/api/characters/"+itoa(janeID), 404, nil)

	resp, err := http.Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Error("CORS header missing")
	}
}

func TestStaticSite(t *testing.T) {
	st, _, _ := setup(t)
	dir := t.TempDir()
	os.WriteFile(dir+"/index.html", []byte("<html>site</html>"), 0o644)
	os.Mkdir(dir+"/assets", 0o755)
	os.WriteFile(dir+"/assets/app.js", []byte("js"), 0o644)
	os.WriteFile(filepath.Dir(dir)+"/secret.txt", []byte("secret"), 0o644)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer((&api.Server{Store: st, Log: log, StaticDir: dir}).Handler())
	defer srv.Close()

	body := func(path string, wantStatus int) string {
		t.Helper()
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != wantStatus {
			t.Errorf("GET %s: status %d, want %d", path, resp.StatusCode, wantStatus)
		}
		return string(b)
	}
	if got := body("/", 200); got != "<html>site</html>" {
		t.Errorf("/ = %q", got)
	}
	if got := body("/rounds/alamo/1", 200); got != "<html>site</html>" {
		t.Errorf("client-side route should get index.html, got %q", got)
	}
	if got := body("/assets/app.js", 200); got != "js" {
		t.Errorf("asset = %q", got)
	}
	// Whatever the status, a path with ".." must never reach the file outside.
	resp, err := http.Get(srv.URL + "/%2e%2e/secret.txt")
	if err != nil {
		t.Fatal(err)
	}
	leaked, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(leaked), "secret") {
		t.Error("path traversal out of the static folder")
	}
	if got := body("/api/nope", 404); !strings.Contains(got, "not found") {
		t.Errorf("unknown API path should be a JSON 404, got %q", got)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestGameDataLookups(t *testing.T) {
	st, srv, _ := setup(t)
	ctx := context.Background()
	id := seed(t, st)

	data := &gamedata.Data{
		Commit: "abc123",
		Jobs: []gamedata.Job{
			{ID: "CMSquadLeader", Name: "Squad Leader", Side: "marine"},
			{ID: "CMRifleman", Name: "Ghost Bar Patron", Side: "other"}, // pretend the game moved this job
		},
		Outcomes: []gamedata.OutcomeText{{Key: "cm-distress-signal-alldied", Outcome: "AllDied", Text: "Nobody made it."}},
	}
	ch, err := st.SaveGameData(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	if ch.JobsChanged != 2 || ch.NewOutcomes != 1 || !ch.Changed() {
		t.Errorf("first save: %+v", ch)
	}
	if ch, err = st.SaveGameData(ctx, data); err != nil || ch.Changed() {
		t.Errorf("saving the same data again should change nothing: %+v %v", ch, err)
	}
	if err := st.Process(ctx, id); err != nil {
		t.Fatal(err)
	}

	var detail store.RoundDetail
	get(t, srv.URL+"/api/rounds/alamo/4242", 200, &detail)
	seen := map[string]store.RosterEntry{}
	for _, e := range detail.Roster {
		seen[e.Job] = e
	}
	if e := seen["CMSquadLeader"]; e.JobName != "Squad Leader" || e.Side != "marine" {
		t.Errorf("squad leader = %+v", e)
	}
	if e := seen["CMRifleman"]; e.JobName != "Ghost Bar Patron" || e.Side != "other" {
		t.Errorf("synced side and name should win over the ID rules: %+v", e)
	}
	if e := seen["CMXenoQueen"]; e.JobName != "" || e.Side != "xeno" {
		t.Errorf("a job missing from the lookup should fall back: %+v", e)
	}
}

func TestXenoRoundsMergeByTag(t *testing.T) {
	st, srv, _ := setup(t)
	ctx := context.Background()
	seed(t, st)

	// A second round: the same player's ravager has a new number and rank,
	// and the queen player returns as a numbered caste with the tag split.
	final, err := os.ReadFile("../replay/testdata/final.yml")
	if err != nil {
		t.Fatal(err)
	}
	second := strings.NewReplacer(
		"roundId: 4242", "roundId: 4243",
		"Ravager (ZYZ-315)", "Elder Ravager (ZYZ-777)",
		"Apex Queen (ARG)", "Young Drone (AR-12-G)",
		"- CMXenoQueen", "- CMXenoDrone",
	).Replace(string(final))
	if second == string(final) {
		t.Fatal("fixture changed: nothing was replaced")
	}
	id, err := st.SaveRaw(ctx, store.RawReplay{
		URL: "https://example.test/replays/alamo/2026/12/17/2026_12_17-01_00-round_4243.zip", Server: "alamo",
		RoundID: 4243, FileStartedAt: time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC), FinalYAML: second, ArchiveSize: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // twice: processing must stay idempotent
		if err := st.Process(ctx, id); err != nil {
			t.Fatal(err)
		}
	}

	var hits struct{ Characters []store.CharacterHit }
	get(t, srv.URL+"/api/characters?q=ZYZ", 200, &hits)
	if len(hits.Characters) != 1 || hits.Characters[0].Name != "ZYZ-###" || hits.Characters[0].Rounds != 2 {
		t.Fatalf("ravager search = %+v", hits.Characters)
	}
	var c store.CharacterDetail
	get(t, srv.URL+"/api/characters/"+itoa(hits.Characters[0].ID), 200, &c)
	hits0 := hits.Characters[0].ID
	if !c.Xeno || len(c.Rounds) != 2 || c.Rounds[0].Name != "Elder Ravager (ZYZ-777)" || c.Rounds[1].Name != "Ravager (ZYZ-315)" {
		t.Errorf("ravager page = %+v", c)
	}
	// Each round's jelly names the xeno as it was called in that round.
	if len(c.Awards) != 2 {
		t.Errorf("jellies from both rounds should be matched: %+v", c.Awards)
	}

	// The queen round "(ARG)" and the numbered round "(AR-12-G)" are one xeno,
	// labelled with the split form.
	get(t, srv.URL+"/api/characters?q=AR", 200, &hits)
	if len(hits.Characters) != 1 || hits.Characters[0].Name != "AR-###-G" || hits.Characters[0].Rounds != 2 {
		t.Errorf("queen search = %+v", hits.Characters)
	}

	// The bare letters find it too, in any case, with or without dashes.
	for _, q := range []string{"arg", "ARG", "ar-g", "AR-%23%23%23-G"} {
		get(t, srv.URL+"/api/characters?q="+q, 200, &hits)
		if len(hits.Characters) != 1 || hits.Characters[0].Name != "AR-###-G" {
			t.Errorf("search %q = %+v", q, hits.Characters)
		}
	}

	// Rosters keep the name of that round and link to the merged character.
	var detail store.RoundDetail
	get(t, srv.URL+"/api/rounds/alamo/4243", 200, &detail)
	found := false
	for _, e := range detail.Roster {
		if e.Name == "Elder Ravager (ZYZ-777)" && e.CharacterID == c.ID {
			found = true
		}
	}
	if !found {
		t.Errorf("roster = %+v", detail.Roster)
	}

	// A xeno that returns within a round is listed once, with the other body attached.
	third := strings.NewReplacer(
		"roundId: 4242", "roundId: 4244",
		"playerOOCName: dave", "playerOOCName: bob",
		"playerICName: Tomas Reyes", "playerICName: Young Runner (ZYZ-901)",
		"playerGuid: 44444444-4444-4444-4444-444444444444", "playerGuid: 22222222-2222-2222-2222-222222222222",
		"- CMRifleman", "- CMXenoRunner",
	).Replace(string(final))
	id3, err := st.SaveRaw(ctx, store.RawReplay{
		URL: "https://example.test/replays/alamo/2026/12/17/2026_12_17-05_00-round_4244.zip", Server: "alamo",
		RoundID: 4244, FileStartedAt: time.Date(2026, 12, 17, 5, 0, 0, 0, time.UTC), FinalYAML: third, ArchiveSize: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Process(ctx, id3); err != nil {
		t.Fatal(err)
	}
	c = store.CharacterDetail{}
	get(t, srv.URL+"/api/characters/"+itoa(hits0), 200, &c)
	if len(c.Rounds) != 3 || c.Rounds[0].RoundID != 4244 || len(c.Rounds[0].Also) != 1 || len(c.Rounds[1].Also) != 0 {
		t.Fatalf("rounds after a double entry = %+v", c.Rounds)
	}
	both := c.Rounds[0].Name + " | " + c.Rounds[0].Also[0].Name
	if !strings.Contains(both, "Ravager (ZYZ-315)") || !strings.Contains(both, "Young Runner (ZYZ-901)") {
		t.Errorf("entries of the double round = %s", both)
	}

	// Regrouping leaves nothing behind.
	if n, err := st.PruneCharacters(ctx); err != nil || n != 0 {
		t.Errorf("prune = %d, %v", n, err)
	}
}
