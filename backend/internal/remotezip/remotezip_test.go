package remotezip

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// buildZip makes an archive shaped like a replay: a small file at the start,
// a lot of incompressible data in the middle, a small file at the end.
func buildZip(t *testing.T, fillerBytes int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	write("_replay/replay.yml", []byte("time: start\n"))
	filler := make([]byte, fillerBytes)
	rand.Read(filler)
	for i := 0; i < 4; i++ {
		write("_replay/data_"+string(rune('0'+i))+".dat", filler[i*fillerBytes/4:(i+1)*fillerBytes/4])
	}
	write("_replay/replay_final.yml", []byte("roundId: 7\n"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractUsesRangeRequests(t *testing.T) {
	archive := buildZip(t, 8<<20)
	var agent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.UserAgent()
		http.ServeContent(w, r, "r.zip", time.Time{}, bytes.NewReader(archive))
	}))
	defer srv.Close()

	c := &Client{UserAgent: "test-agent"}
	res, err := c.Extract(context.Background(), srv.URL, "_replay/replay_final.yml", "_replay/replay.yml", "missing.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Files["_replay/replay_final.yml"]); got != "roundId: 7\n" {
		t.Errorf("final = %q", got)
	}
	if got := string(res.Files["_replay/replay.yml"]); got != "time: start\n" {
		t.Errorf("start = %q", got)
	}
	if _, ok := res.Files["missing.txt"]; ok {
		t.Error("missing file should be absent")
	}
	if res.ArchiveSize != int64(len(archive)) {
		t.Errorf("archive size = %d, want %d", res.ArchiveSize, len(archive))
	}
	if res.BytesFetched >= res.ArchiveSize/2 {
		t.Errorf("fetched %d of %d bytes: range requests are not saving anything", res.BytesFetched, res.ArchiveSize)
	}
	if agent != "test-agent" {
		t.Errorf("user agent = %q", agent)
	}
}

func TestExtractSmallArchive(t *testing.T) {
	archive := buildZip(t, 1024) // smaller than the tail: one request covers it
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "r.zip", time.Time{}, bytes.NewReader(archive))
	}))
	defer srv.Close()
	res, err := (&Client{}).Extract(context.Background(), srv.URL, "_replay/replay.yml")
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Files["_replay/replay.yml"]) != "time: start\n" || res.BytesFetched != int64(len(archive)) {
		t.Errorf("unexpected result: fetched=%d files=%v", res.BytesFetched, res.Files)
	}
}

func TestExtractRefusesFullDownload(t *testing.T) {
	archive := buildZip(t, 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive) // ignores Range
	}))
	defer srv.Close()
	if _, err := (&Client{}).Extract(context.Background(), srv.URL, "x"); !errors.Is(err, ErrNoRangeSupport) {
		t.Errorf("err = %v, want ErrNoRangeSupport", err)
	}
}

func TestExtractHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := (&Client{}).Extract(context.Background(), srv.URL, "x"); err == nil {
		t.Error("expected an error for a 404")
	}
}
