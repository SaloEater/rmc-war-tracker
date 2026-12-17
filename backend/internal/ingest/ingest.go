// Package ingest ties the crawler, the remote zip reader and the store
// together: find replays that are not stored yet, download their metadata,
// save it raw and build the derived rows.
package ingest

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"wartracker/internal/crawler"
	"wartracker/internal/remotezip"
	"wartracker/internal/replay"
	"wartracker/internal/store"
)

// Source is one game server's replay folder.
type Source struct {
	Server string // folder label; the name shown on the site comes from the replay metadata
	URL    string // directory index, e.g. https://host/replays/alamo/
}

// Ingester runs ingestion passes.
type Ingester struct {
	Store   *store.Store
	Crawler *crawler.Crawler
	Zip     *remotezip.Client
	Sources []Source
	Delay   time.Duration // pause between replay downloads
	Log     *slog.Logger
}

// Stats summarises one pass.
type Stats struct {
	Listed, New, Saved, Failed int
	BytesFetched               int64
}

// Run ingests every replay dated on or after since that is not stored yet.
// A failure on one replay is logged and does not stop the pass; that replay is
// simply retried on the next run because nothing was stored for it.
func (in *Ingester) Run(ctx context.Context, since time.Time, limit int) (Stats, error) {
	var st Stats
	known, err := in.Store.KnownURLs(ctx)
	if err != nil {
		return st, err
	}
	for _, src := range in.Sources {
		refs, err := in.Crawler.List(ctx, src.URL, src.Server, since)
		if err != nil {
			return st, fmt.Errorf("ingest: listing %s: %w", src.Server, err)
		}
		st.Listed += len(refs)
		for _, ref := range refs {
			if known[ref.URL] {
				continue
			}
			if limit > 0 && st.New >= limit {
				return st, nil
			}
			st.New++
			n, err := in.one(ctx, ref)
			st.BytesFetched += n
			if err != nil {
				if ctx.Err() != nil {
					return st, ctx.Err()
				}
				st.Failed++
				in.Log.Warn("replay failed", "url", ref.URL, "err", err)
			} else {
				st.Saved++
				in.Log.Info("replay ingested", "server", ref.Server, "round", ref.RoundID, "bytes", n)
			}
			select {
			case <-time.After(in.Delay):
			case <-ctx.Done():
				return st, ctx.Err()
			}
		}
	}
	return st, nil
}

func (in *Ingester) one(ctx context.Context, ref crawler.Ref) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	res, err := in.Zip.Extract(ctx, ref.URL, replay.FinalPath, replay.StartPath)
	if err != nil {
		return 0, err
	}
	final, ok := res.Files[replay.FinalPath]
	if !ok {
		// Happens for recordings that were cut short (server crash).
		return res.BytesFetched, fmt.Errorf("no %s in archive", replay.FinalPath)
	}
	if _, err := replay.ParseFinal(final); err != nil {
		return res.BytesFetched, err
	}
	id, err := in.Store.SaveRaw(ctx, store.RawReplay{
		URL: ref.URL, Server: ref.Server, RoundID: ref.RoundID, FileStartedAt: ref.StartedAt,
		FinalYAML: string(final), StartYAML: string(res.Files[replay.StartPath]), ArchiveSize: res.ArchiveSize,
	})
	if err != nil {
		return res.BytesFetched, err
	}
	return res.BytesFetched, in.Store.Process(ctx, id)
}
