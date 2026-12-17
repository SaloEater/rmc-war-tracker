// Package crawler discovers replay files on a static file server that exposes
// an nginx-style directory index laid out as <server>/<yyyy>/<mm>/<dd>/*.zip.
package crawler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Ref points at one replay zip.
type Ref struct {
	URL       string
	Server    string
	RoundID   int
	StartedAt time.Time // from the file name, UTC, minute precision
}

// Crawler walks a replay host.
type Crawler struct {
	HTTP      *http.Client
	UserAgent string
	Delay     time.Duration // pause between requests, to stay polite
}

var (
	hrefRe = regexp.MustCompile(`href="([^"?#]+)"`)
	fileRe = regexp.MustCompile(`(\d{4}_\d{2}_\d{2}-\d{2}_\d{2})-round_(\d+)\.zip$`)
)

// ParseFileName extracts the start time and round number from a replay file name.
func ParseFileName(name string) (time.Time, int, bool) {
	m := fileRe.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, 0, false
	}
	t, err := time.ParseInLocation("2006_01_02-15_04", m[1], time.UTC)
	if err != nil {
		return time.Time{}, 0, false
	}
	id, err := strconv.Atoi(m[2])
	if err != nil {
		return time.Time{}, 0, false
	}
	return t, id, true
}

// List returns every replay under serverURL (e.g. ".../replays/alamo/") whose
// day folder is on or after since, oldest first. Folders for earlier dates are
// not requested at all, so an incremental run costs only a handful of requests.
func (c *Crawler) List(ctx context.Context, serverURL, server string, since time.Time) ([]Ref, error) {
	if !strings.HasSuffix(serverURL, "/") {
		serverURL += "/"
	}
	since = since.UTC()
	var refs []Ref
	years, err := c.dirs(ctx, serverURL)
	if err != nil {
		return nil, err
	}
	for _, y := range years {
		if y.n < since.Year() {
			continue
		}
		months, err := c.dirs(ctx, y.url)
		if err != nil {
			return nil, err
		}
		for _, m := range months {
			if y.n == since.Year() && m.n < int(since.Month()) {
				continue
			}
			days, err := c.dirs(ctx, m.url)
			if err != nil {
				return nil, err
			}
			for _, d := range days {
				if y.n == since.Year() && m.n == int(since.Month()) && d.n < since.Day() {
					continue
				}
				links, err := c.links(ctx, d.url)
				if err != nil {
					return nil, err
				}
				for _, l := range links {
					t, id, ok := ParseFileName(l)
					if !ok {
						continue
					}
					refs = append(refs, Ref{URL: l, Server: server, RoundID: id, StartedAt: t})
				}
			}
		}
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].StartedAt.Before(refs[j].StartedAt) })
	return refs, nil
}

type numDir struct {
	n   int
	url string
}

// dirs returns the numerically named sub-directories of a listing.
func (c *Crawler) dirs(ctx context.Context, listingURL string) ([]numDir, error) {
	links, err := c.links(ctx, listingURL)
	if err != nil {
		return nil, err
	}
	var out []numDir
	for _, l := range links {
		if !strings.HasSuffix(l, "/") {
			continue
		}
		parts := strings.Split(strings.TrimSuffix(l, "/"), "/")
		if n, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
			out = append(out, numDir{n, l})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].n < out[j].n })
	return out, nil
}

// links fetches a directory index and returns its child links as absolute
// URLs. Links that leave the directory (such as "../") are dropped.
func (c *Crawler) links(ctx context.Context, listingURL string) ([]string, error) {
	base, err := url.Parse(listingURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, listingURL, nil)
	if err != nil {
		return nil, err
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	if c.Delay > 0 {
		select {
		case <-time.After(c.Delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("crawler: GET %s: %s", listingURL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range hrefRe.FindAllStringSubmatch(string(body), -1) {
		u, err := base.Parse(m[1])
		if err != nil {
			continue
		}
		abs := u.String()
		if !strings.HasPrefix(abs, listingURL) || abs == listingURL {
			continue
		}
		out = append(out, abs)
	}
	return out, nil
}
