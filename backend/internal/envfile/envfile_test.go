package envfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	os.WriteFile(path, []byte("\ufeff# comment\n\nEF_PLAIN=abc\nexport EF_QUOTED=\"two words\"\nEF_SECRET=a+b/c=d#e\nEF_EMPTY=\nEF_KEEP=from-file\n  EF_SPACED = 'x'  \n"), 0o600)
	t.Setenv("EF_KEEP", "from-environment")
	for _, k := range []string{"EF_PLAIN", "EF_QUOTED", "EF_SECRET", "EF_EMPTY", "EF_SPACED"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	used, err := Load(filepath.Join(dir, "missing"), path)
	if err != nil || used != path {
		t.Fatalf("Load = %q, %v", used, err)
	}
	want := map[string]string{
		"EF_PLAIN": "abc", "EF_QUOTED": "two words", "EF_SECRET": "a+b/c=d#e", "EF_EMPTY": "",
		"EF_KEEP":   "from-environment", // the real environment wins
		"EF_SPACED": "x",
	}
	for k, v := range want {
		if got := os.Getenv(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestLoadNoFile(t *testing.T) {
	if used, err := Load(filepath.Join(t.TempDir(), ".env")); used != "" || err != nil {
		t.Errorf("a missing file should be fine: %q %v", used, err)
	}
}

func TestLoadBadLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte("OK=1\nthis is not a setting\n"), 0o600)
	if _, err := Load(path); err == nil {
		t.Error("a malformed line should be reported, not skipped")
	}
}
