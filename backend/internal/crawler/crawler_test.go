package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func index(path string, names ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<html><body><h1>Index of %s</h1><hr><pre><a href=\"../\">../</a>\n", path)
	for _, n := range names {
		fmt.Fprintf(&b, "<a href=\"%s\">%s</a>    16-Dec-2026 02:49    123\n", n, n)
	}
	b.WriteString("</pre><hr></body></html>")
	return b.String()
}

func fakeHost(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	pages := map[string]string{
		"/replays/alamo/":            index("/replays/alamo/", "2025/", "2026/"),
		"/replays/alamo/2025/":       index("/replays/alamo/2025/", "12/"),
		"/replays/alamo/2025/12/":    index("/replays/alamo/2025/12/", "31/"),
		"/replays/alamo/2025/12/31/": index("x", "2025_12_31-23_10-round_100.zip"),
		"/replays/alamo/2026/":       index("/replays/alamo/2026/", "11/", "12/"),
		"/replays/alamo/2026/11/":    index("x", "30/"),
		"/replays/alamo/2026/11/30/": index("x", "2026_11_30-10_00-round_200.zip"),
		"/replays/alamo/2026/12/":    index("x", "15/", "16/"),
		"/replays/alamo/2026/12/15/": index("x", "2026_12_15-05_06-round_300.zip"),
		"/replays/alamo/2026/12/16/": index("x", "2026_12_16-22_57-round_302.zip", "2026_12_16-01_10-round_301.zip", "notes.txt", "broken-name.zip"),
	}
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		page, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(page))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestParseFileName(t *testing.T) {
	at, id, ok := ParseFileName("https://h/replays/alamo/2026/12/16/2026_12_16-22_57-round_15965.zip")
	if !ok || id != 15965 || !at.Equal(time.Date(2026, 12, 16, 22, 57, 0, 0, time.UTC)) {
		t.Errorf("got %v %d %v", at, id, ok)
	}
	for _, bad := range []string{"notes.txt", "round_1.zip", "2026_13_40-99_99-round_1.zip"} {
		if _, _, ok := ParseFileName(bad); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
}

func TestListAll(t *testing.T) {
	srv, _ := fakeHost(t)
	refs, err := (&Crawler{}).List(context.Background(), srv.URL+"/replays/alamo", "alamo", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int
	for _, r := range refs {
		ids = append(ids, r.RoundID)
		if r.Server != "alamo" || !strings.HasPrefix(r.URL, srv.URL+"/replays/alamo/") {
			t.Errorf("bad ref %+v", r)
		}
	}
	if fmt.Sprint(ids) != "[100 200 300 301 302]" {
		t.Errorf("rounds = %v, want oldest first with junk files skipped", ids)
	}
}

func TestListSinceSkipsOldFolders(t *testing.T) {
	srv, hits := fakeHost(t)
	refs, err := (&Crawler{}).List(context.Background(), srv.URL+"/replays/alamo/", "alamo", time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 || refs[0].RoundID != 301 || refs[1].RoundID != 302 {
		t.Errorf("refs = %+v", refs)
	}
	for _, h := range *hits {
		if strings.Contains(h, "/2025/") || strings.Contains(h, "/2026/11/") || strings.HasSuffix(h, "/12/15/") {
			t.Errorf("requested a folder older than the cutoff: %s", h)
		}
	}
}

func TestListReportsHTTPErrors(t *testing.T) {
	srv, _ := fakeHost(t)
	if _, err := (&Crawler{}).List(context.Background(), srv.URL+"/replays/nowhere/", "x", time.Time{}); err == nil {
		t.Error("expected an error for a missing folder")
	}
}
