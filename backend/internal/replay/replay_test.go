package replay

import (
	"os"
	"testing"
	"time"
)

func TestParseTimeSpan(t *testing.T) {
	cases := map[string]time.Duration{
		"02:11:16.2587904":   2*time.Hour + 11*time.Minute + 16*time.Second + 258790400*time.Nanosecond,
		"00:46:02":           46*time.Minute + 2*time.Second,
		"2.15:43:45.1068936": 63*time.Hour + 43*time.Minute + 45*time.Second + 106893600*time.Nanosecond,
	}
	for in, want := range cases {
		got, err := ParseTimeSpan(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if d := got - want; d < -time.Microsecond || d > time.Microsecond {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
	for _, bad := range []string{"", "12", "aa:bb:cc", "1:2"} {
		if _, err := ParseTimeSpan(bad); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
}

func TestParseFinal(t *testing.T) {
	data, err := os.ReadFile("testdata/final.yml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := ParseFinal(data)
	if err != nil {
		t.Fatal(err)
	}
	if f.RoundID != 4242 || f.ServerName != "alamo" || f.Gamemode != "Distress Signal" {
		t.Errorf("unexpected header: %+v", f)
	}
	if len(f.Maps) != 2 || f.Maps[1] != "Shivas Snowball" {
		t.Errorf("maps = %v", f.Maps)
	}
	if len(f.Players) != 7 {
		t.Fatalf("players = %d, want 7", len(f.Players))
	}
	if !f.Players[3].Observer || f.Players[0].Observer {
		t.Errorf("observer flags wrong: %+v %+v", f.Players[0], f.Players[3])
	}
	if got := f.Players[1].JobPrototypes; len(got) != 4 || got[0] != "CMXenoRavager" {
		t.Errorf("jobs = %v", got)
	}
}

func TestParseFinalRejectsGarbage(t *testing.T) {
	if _, err := ParseFinal([]byte("just: nothing")); err == nil {
		t.Error("expected an error for metadata without round or maps")
	}
	if _, err := ParseFinal([]byte(":\n\t- not yaml")); err == nil {
		t.Error("expected an error for invalid YAML")
	}
}

func TestParseStart(t *testing.T) {
	data, err := os.ReadFile("testdata/start.yml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseStart(data)
	if err != nil {
		t.Fatal(err)
	}
	at, err := s.StartedAt()
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 16, 22, 57, 52, 0, time.UTC); !at.Equal(want) {
		t.Errorf("started at %v, want %v", at, want)
	}
	if s.ForkID != "rmc14" || len(s.ForkVersion) != 40 {
		t.Errorf("fork = %q %q", s.ForkID, s.ForkVersion)
	}
}
