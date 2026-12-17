// Command wartracker ingests RMC-14 replay metadata and serves the API.
//
//	wartracker migrate              apply database migrations
//	wartracker ingest [flags]       fetch replays that are not stored yet
//	wartracker reprocess            rebuild derived tables from stored raw data
//	wartracker serve [flags]        run the HTTP API (and optional periodic ingest)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"wartracker/internal/api"
	"wartracker/internal/crawler"
	"wartracker/internal/ingest"
	"wartracker/internal/remotezip"
	"wartracker/internal/store"
)

const (
	defaultDSN     = "postgres://wartracker:wartracker@localhost:5432/wartracker?sslmode=disable"
	defaultSources = "alamo=https://replays.rouny-ss14.com/replays/alamo/,normandy=https://replays.rouny-ss14.com/replays/normandy/"
	defaultUA      = "rmc-war-tracker/0.1 (community stats project)"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: wartracker <migrate|ingest|reprocess|serve> [flags]")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log, os.Args[1], os.Args[2:]); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dsn := fs.String("db", env("DATABASE_URL", defaultDSN), "Postgres connection string (env DATABASE_URL)")
	sources := fs.String("sources", env("REPLAY_SOURCES", defaultSources), "comma-separated name=url replay folders (env REPLAY_SOURCES)")
	ua := fs.String("user-agent", env("USER_AGENT", defaultUA), "User-Agent sent to the replay host (env USER_AGENT)")
	since := fs.String("since", "", "ingest: only replays on or after this date, YYYY-MM-DD (default: 3 days ago)")
	limit := fs.Int("limit", 0, "ingest: stop after this many new replays (0 = no limit)")
	delay := fs.Duration("delay", 500*time.Millisecond, "ingest: pause between replay downloads")
	addr := fs.String("addr", env("LISTEN_ADDR", ":8080"), "serve: listen address (env LISTEN_ADDR)")
	every := fs.Duration("ingest-every", 0, "serve: also ingest on this interval, e.g. 10m (0 = off)")
	origin := fs.String("allow-origin", env("ALLOW_ORIGIN", ""), "serve: Access-Control-Allow-Origin value (env ALLOW_ORIGIN)")
	static := fs.String("static", env("STATIC_DIR", ""), "serve: folder with the built website, e.g. ../frontend/dist (env STATIC_DIR)")
	fs.Parse(args)

	st, err := store.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return err
	}

	newIngester := func() (*ingest.Ingester, error) {
		srcs, err := parseSources(*sources)
		if err != nil {
			return nil, err
		}
		hc := &http.Client{Timeout: 90 * time.Second}
		return &ingest.Ingester{
			Store:   st,
			Crawler: &crawler.Crawler{HTTP: hc, UserAgent: *ua, Delay: 200 * time.Millisecond},
			Zip:     &remotezip.Client{HTTP: hc, UserAgent: *ua},
			Sources: srcs,
			Delay:   *delay,
			Log:     log,
		}, nil
	}

	switch cmd {
	case "migrate":
		log.Info("migrations applied")
		return nil

	case "ingest":
		in, err := newIngester()
		if err != nil {
			return err
		}
		from := time.Now().UTC().AddDate(0, 0, -3)
		if *since != "" {
			if from, err = time.ParseInLocation("2006-01-02", *since, time.UTC); err != nil {
				return fmt.Errorf("bad -since: %w", err)
			}
		}
		stats, err := in.Run(ctx, from, *limit)
		log.Info("ingest finished", "listed", stats.Listed, "new", stats.New, "saved", stats.Saved,
			"failed", stats.Failed, "mb_fetched", stats.BytesFetched>>20)
		return err

	case "reprocess":
		ids, err := st.RawIDs(ctx)
		if err != nil {
			return err
		}
		failed := 0
		for _, id := range ids {
			if err := st.Process(ctx, id); err != nil {
				failed++
				log.Warn("reprocess failed", "raw_id", id, "err", err)
			}
		}
		log.Info("reprocess finished", "replays", len(ids), "failed", failed)
		return nil

	case "serve":
		if *every > 0 {
			in, err := newIngester()
			if err != nil {
				return err
			}
			go func() {
				for {
					stats, err := in.Run(ctx, time.Now().UTC().AddDate(0, 0, -3), 0)
					if err != nil && ctx.Err() == nil {
						log.Warn("periodic ingest failed", "err", err)
					} else if stats.New > 0 {
						log.Info("periodic ingest", "saved", stats.Saved, "failed", stats.Failed)
					}
					select {
					case <-time.After(*every):
					case <-ctx.Done():
						return
					}
				}
			}()
		}
		srv := &http.Server{
			Addr:              *addr,
			Handler:           (&api.Server{Store: st, Log: log, AllowOrigin: *origin, StaticDir: *static}).Handler(),
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			<-ctx.Done()
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			srv.Shutdown(shutdown)
		}()
		log.Info("listening", "addr", *addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
	return fmt.Errorf("unknown command %q", cmd)
}

func parseSources(s string) ([]ingest.Source, error) {
	var out []ingest.Source
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, url, ok := strings.Cut(part, "=")
		if !ok || name == "" || url == "" {
			return nil, fmt.Errorf("bad source %q, want name=url", part)
		}
		out = append(out, ingest.Source{Server: name, URL: url})
	}
	if len(out) == 0 {
		return nil, errors.New("no replay sources configured")
	}
	return out, nil
}
