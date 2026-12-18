// Command wartracker ingests RMC-14 replay metadata and serves the API.
//
//	wartracker migrate              apply database migrations
//	wartracker ingest [flags]       fetch replays that are not stored yet
//	wartracker reprocess            rebuild derived tables from stored raw data
//	wartracker sync-gamedata        refresh job names, factions and result sentences from the RMC-14 repository
//	wartracker serve [flags]        run the HTTP API (and optional periodic ingest)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"wartracker/internal/api"
	"wartracker/internal/auth"
	"wartracker/internal/crawler"
	"wartracker/internal/envfile"
	"wartracker/internal/gamedata"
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

// envDuration and envBool read optional settings; a bad value stops the
// program rather than being silently ignored.
func envDuration(key string) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return 0
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s=%q is not a duration like 10m or 24h\n", key, v)
		os.Exit(2)
	}
	return d
}

func envBool(key string) bool {
	v := os.Getenv(key)
	if v == "" {
		return false
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s=%q must be true or false\n", key, v)
		os.Exit(2)
	}
	return b
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	// Settings file: ENV_FILE if given, otherwise .env here or one folder
	// up (the repository root when started from backend/).
	candidates := []string{".env", filepath.Join("..", ".env")}
	if p := os.Getenv("ENV_FILE"); p != "" {
		candidates = []string{p}
	}
	if used, err := envfile.Load(candidates...); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	} else if used != "" {
		log.Info("settings loaded", "file", used)
	} else if p := os.Getenv("ENV_FILE"); p != "" {
		log.Error("fatal", "err", "ENV_FILE "+p+" does not exist")
		os.Exit(1)
	}
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: wartracker <migrate|ingest|reprocess|sync-gamedata|serve> [flags]")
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
	every := fs.Duration("ingest-every", envDuration("INGEST_EVERY"), "serve: also ingest on this interval, e.g. 10m (0 = off; env INGEST_EVERY)")
	origin := fs.String("allow-origin", env("ALLOW_ORIGIN", ""), "serve: Access-Control-Allow-Origin value (env ALLOW_ORIGIN)")
	static := fs.String("static", env("STATIC_DIR", ""), "serve: folder with the built website, e.g. ../frontend/dist (env STATIC_DIR)")
	gameRepo := fs.String("game-repo", env("GAME_REPO", gamedata.DefaultRepo), "sync-gamedata: RMC-14 repository URL (env GAME_REPO)")
	gameRef := fs.String("game-ref", env("GAME_REF", "master"), "sync-gamedata: branch or tag to read (env GAME_REF)")
	gameDir := fs.String("game-dir", env("GAME_DIR", ""), "sync-gamedata: folder for the partial checkout (default: in the user cache folder; env GAME_DIR)")
	syncEvery := fs.Duration("sync-gamedata-every", envDuration("SYNC_GAMEDATA_EVERY"), "serve: also sync game data on this interval, e.g. 24h (0 = off; env SYNC_GAMEDATA_EVERY)")
	publicURL := fs.String("public-url", env("PUBLIC_URL", ""), "serve: the site's address as players see it, e.g. https://war.example.org (env PUBLIC_URL)")
	oidcIssuer := fs.String("oidc-issuer", env("OIDC_ISSUER", auth.DefaultIssuer), "serve: SS14 account service (env OIDC_ISSUER)")
	oidcID := fs.String("oidc-client-id", env("OIDC_CLIENT_ID", ""), "serve: client ID issued by the account service; enables login (env OIDC_CLIENT_ID)")
	oidcSecret := env("OIDC_CLIENT_SECRET", "") // environment only: flags show up in process lists
	campaignStart := fs.String("campaign-start", os.Getenv("CAMPAIGN_START"), "serve: date (YYYY-MM-DD, UTC) the current period counts from until a first siege has ended (env CAMPAIGN_START)")
	devLogin := fs.Bool("dev-login", envBool("DEV_LOGIN"), "serve: allow login as any player WITHOUT a password, for local testing only (env DEV_LOGIN)")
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

	reprocess := func() error {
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
		pruned, err := st.PruneCharacters(ctx)
		if err != nil {
			return err
		}
		log.Info("reprocess finished", "replays", len(ids), "failed", failed, "characters_removed", pruned)
		return nil
	}

	// syncGameData refreshes the lookups and, when something changed,
	// rebuilds the derived tables so old rounds pick the change up.
	syncGameData := func() error {
		dir := *gameDir
		if dir == "" {
			cache, err := os.UserCacheDir()
			if err != nil {
				return fmt.Errorf("no cache folder, set -game-dir: %w", err)
			}
			dir = filepath.Join(cache, "rmc-war-tracker", "gamedata")
		}
		commit, err := gamedata.Fetch(ctx, *gameRepo, *gameRef, dir)
		if err != nil {
			return err
		}
		data, err := gamedata.Load(dir)
		if err != nil {
			return err
		}
		data.Commit = commit
		for _, w := range data.Warnings {
			log.Warn("game data file skipped", "detail", w)
		}
		ch, err := st.SaveGameData(ctx, data)
		if err != nil {
			return err
		}
		log.Info("game data synced", "commit", commit, "jobs", len(data.Jobs), "sentences", len(data.Outcomes),
			"jobs_changed", ch.JobsChanged, "new_sentences", ch.NewOutcomes)
		if ch.Changed() {
			return reprocess()
		}
		return nil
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
		return reprocess()

	case "sync-gamedata":
		return syncGameData()

	case "serve":
		if *syncEvery > 0 {
			go func() {
				for {
					if err := syncGameData(); err != nil && ctx.Err() == nil {
						log.Warn("periodic game data sync failed", "err", err)
					}
					select {
					case <-time.After(*syncEvery):
					case <-ctx.Done():
						return
					}
				}
			}()
		}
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
		var start time.Time
		if *campaignStart != "" {
			if start, err = time.Parse(time.DateOnly, *campaignStart); err != nil {
				return fmt.Errorf("CAMPAIGN_START must be a date like 2026-12-01: %w", err)
			}
		}
		apiSrv := &api.Server{CampaignStart: start, Store: st, Log: log, AllowOrigin: *origin, StaticDir: *static, PublicURL: *publicURL, DevLogin: *devLogin}
		if *oidcID != "" {
			if apiSrv.Auth, err = auth.New(auth.Config{Issuer: *oidcIssuer, ClientID: *oidcID, ClientSecret: oidcSecret, PublicURL: *publicURL}); err != nil {
				return fmt.Errorf("login needs -oidc-client-id, OIDC_CLIENT_SECRET and -public-url: %w", err)
			}
			log.Info("login enabled", "issuer", *oidcIssuer, "redirect_uri", strings.TrimRight(*publicURL, "/")+auth.CallbackPath)
		}
		if *devLogin {
			host, _, _ := net.SplitHostPort(*addr)
			if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
				return errors.New("-dev-login lets anyone log in as any player; it only runs with -addr on localhost, e.g. -addr 127.0.0.1:8080")
			}
			log.Warn("DEV LOGIN IS ON: anyone who can reach this server can log in as any player")
		}
		srv := &http.Server{
			Addr:              *addr,
			Handler:           apiSrv.Handler(),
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
