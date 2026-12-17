// Package envfile loads settings from a .env file into the process
// environment, so the server can be started without typing flags.
package envfile

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// Load reads KEY=VALUE lines from the first of paths that exists and sets
// each as an environment variable, unless the variable is already set: the
// real environment always wins. It returns the path used, or "" when none of
// the files exist, which is not an error.
func Load(paths ...string) (string, error) {
	for _, path := range paths {
		f, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for n := 1; sc.Scan(); n++ {
			key, value, ok, err := parseLine(sc.Text())
			if err != nil {
				return "", fmt.Errorf("%s line %d: %w", path, n, err)
			}
			if !ok {
				continue
			}
			if _, set := os.LookupEnv(key); !set {
				os.Setenv(key, value)
			}
		}
		return path, sc.Err()
	}
	return "", nil
}

// parseLine understands blank lines, # comments, an optional "export "
// prefix and values in single or double quotes. Unquoted values are taken
// literally up to the end of the line, so secrets containing #, + or = work.
func parseLine(line string) (key, value string, ok bool, err error) {
	line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false, nil
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
	key, value, found := strings.Cut(line, "=")
	key = strings.TrimSpace(key)
	if !found || key == "" || strings.ContainsAny(key, " \t") {
		return "", "", false, errors.New("expected NAME=value")
	}
	value = strings.TrimSpace(value)
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		value = value[1 : len(value)-1]
	}
	return key, value, true, nil
}
