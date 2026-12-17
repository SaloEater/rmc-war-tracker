# RMC-14 War Tracker

A fan-made site that gives [RMC-14](https://github.com/RMC-14/RMC-14) rounds a persistent meaning: every finished round is recorded, attributed to a planet and a winning side, and (later) moves that planet's campaign progress.

The full project brief, including the data source and its quirks, is in [`docs/spec.md`](docs/spec.md).

## Status

| Part | State |
|---|---|
| Ingestion of replay metadata | Working |
| Derived data: winner, sides, roles, medals, memorial | Working |
| Read-only JSON API | Working |
| Campaign rules (planet progress, sieges) | Not started |
| Login with SS14 account, opt-out UI | Not started (the `hidden` flag exists in the database and the API honours it) |
| Sync of job names, factions and result sentences from the RMC-14 repo | Working (`wartracker sync-gamedata`) |
| Website (React): planets, rounds, round page, characters, three themes | Working |

## How it works

The RMC-14 servers publish each round as an ~800 MB replay zip on a static file host. The tracker never downloads a whole zip. It reads the last 1.5 MiB with an HTTP range request, which contains the zip directory and the small metadata file `_replay/replay_final.yml`, plus a few kilobytes from the start for `_replay/replay.yml`. That is about 1.6 MB per round.

The raw metadata is stored verbatim. Everything shown on the site is derived from it and can be rebuilt at any time with `wartracker reprocess`, for example after a rule or lookup change.

## Running the backend

Requirements: Go 1.25+ (older Go downloads the toolchain automatically) and PostgreSQL 16.

```bash
docker compose up -d
```

```bash
cd backend && go build -o wartracker ./cmd/wartracker
```

Fetch the last three days of rounds (the default), or pick a start date:

```bash
./wartracker ingest
```

```bash
./wartracker ingest -since 2026-12-01
```

Serve the API on port 8080 and keep ingesting every 10 minutes:

```bash
./wartracker serve -ingest-every 10m
```

Other commands: `migrate` (apply schema only; every command does this on start) and `reprocess` (rebuild derived tables from stored raw data).

### Game data sync

Job display names, which faction each job belongs to, and the sentences that announce each result come from the RMC-14 repository, so new jobs and reworded results need no code change:

```bash
./wartracker sync-gamedata
```

This needs the `git` command. It downloads only the two folders it reads (a few megabytes) into the user cache folder, stores the result in the `job_lookup` and `outcome_texts` tables, and rebuilds the derived tables if anything changed. Run it once after the first ingest; to keep it fresh, add `-sync-gamedata-every 24h` to `serve`.

Nothing is ever removed from those tables, so jobs the game has dropped and old wordings of a result still resolve for old rounds. Jobs the public repository does not list (some servers run private event roles) fall back to rules based on the job ID in `internal/process`, as do all jobs before the first sync.

### Configuration

| Flag | Environment variable | Default |
|---|---|---|
| `-db` | `DATABASE_URL` | `postgres://wartracker:wartracker@localhost:5432/wartracker?sslmode=disable` |
| `-sources` | `REPLAY_SOURCES` | the two RMC-14 replay folders |
| `-user-agent` | `USER_AGENT` | `rmc-war-tracker/0.1 (community stats project)` |
| `-addr` | `LISTEN_ADDR` | `:8080` |
| `-allow-origin` | `ALLOW_ORIGIN` | none |
| `-static` | `STATIC_DIR` | none (API only) |
| `-game-repo` | `GAME_REPO` | `https://github.com/RMC-14/RMC-14` |
| `-game-ref` | `GAME_REF` | `master` |
| `-game-dir` | `GAME_DIR` | `rmc-war-tracker/gamedata` in the user cache folder |

A full backfill is one request of about 1.6 MB per round with a 0.5 s pause in between (`-delay`). The replay host belongs to the RMC-14 team: keep the pause, and put a way to contact you in the User-Agent.

## API

All endpoints are `GET` and return JSON.

| Endpoint | Returns |
|---|---|
| `/api/health` | Counts of stored replays, rounds, accounts, characters |
| `/api/planets` | Win record, average length and last round per planet |
| `/api/rounds?planet=&winner=&outcome=&server=&limit=&offset=` | Rounds, newest first, with the total for the filter |
| `/api/rounds/{server}/{roundId}` | One round: result, roster by side, medals and jellies, memorial |
| `/api/stats/daily?days=30` | Rounds and wins per side per UTC day |
| `/api/characters?q=` | Character search by name prefix (at least 2 letters) |
| `/api/characters/{id}` | One character: rounds, roles, win/loss, awards |

`winner` is `marine`, `xeno`, `draw` or `unknown`. `outcome` is one of the game's result names (`MajorMarineVictory`, `MinorXenoVictory`, …) or `Unclassified` for admin events.

The API never returns account names or account IDs. Characters of accounts marked `hidden` are masked on rosters and absent from search and character pages.

## Running the website

Requirements: Node.js 22+.

For development, start the API (`./wartracker serve`) and then the dev server, which proxies `/api` to port 8080:

```bash
cd frontend && npm install && npm run dev
```

For production, build the site and let the backend serve it alongside the API:

```bash
cd frontend && npm run build
```

```bash
cd backend && ./wartracker serve -static ../frontend/dist -ingest-every 10m
```

The planet bars currently show the plain win record. They will show campaign progress once the campaign rules exist.

## Tests

```bash
cd backend && go test ./...
```

The API tests need a scratch database, which they wipe:

```bash
TEST_DATABASE_URL="postgres://wartracker:wartracker@localhost:5432/wartracker_test?sslmode=disable" go test ./...
```

The frontend has no automated tests yet; `npm run build` type-checks it.

## Layout

```
docs/spec.md                 project brief
backend/cmd/wartracker       command-line entry point
backend/internal/remotezip   read single files from a remote zip via range requests
backend/internal/crawler     walk the replay host's directory listing
backend/internal/replay      metadata file formats
backend/internal/process     winner, side, awards: pure functions of the raw file
backend/internal/gamedata    job names, factions and result sentences read from the RMC-14 repo
backend/internal/store       Postgres schema and queries
backend/internal/ingest      crawl, download, store, process
backend/internal/api         HTTP API, optional static site
frontend/src/pages           one file per page
frontend/src/components      shared pieces: tug-of-war bar, rounds table
frontend/src/styles.css      all styling; the three themes are CSS variables at the top
```
