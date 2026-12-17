# RMC-14 War Tracker — Project Brief

This document describes a fan-made website to be built from scratch. It is written for a reader with no prior context. It contains the goal, the data source and its exact format, the features, the campaign rules, the data model, and the open questions.

Facts marked **(verified)** were checked against source code or a live response on 2026-12-17. Facts marked **(unverified)** are inferred and must be checked before relying on them.

---

## 1. Background

**RMC-14** (https://github.com/RMC-14/RMC-14) is an open-source game built on the Space Station 14 engine. It is an asymmetric multiplayer game: human players are split between **marines** (a ship crew that lands on a planet) and **xenonids** ("xenos", an alien hive on that planet). Each round lasts roughly 45–130 minutes and ends with one side winning. Rounds are independent: nothing carries over from one to the next.

The servers run about 16 rounds a day on the main server. A player may be a marine in one round and a xeno in the next. One account can have several characters.

## 2. Goal

Build a **separate website with its own backend and database** (not part of the RMC-14 repository) that gives rounds a persistent meaning, inspired by the galactic war in Helldivers 2:

- Every finished round moves a progress bar for the planet it was played on.
- Players can see that "their" win counted, browse past rounds, and look up characters.
- Later, when a planet's bar reaches a threshold, the site announces a "siege". For now this is only an announcement on the site; it does not change the game.

The first version is deliberately small. The plan is to build it, get players interested, and only then propose in-game integration to the RMC-14 maintainers. **The site must work with zero changes to the game.**

The name "War Tracker" is a placeholder.

## 3. Data source

### 3.1 Where the data comes from

The RMC-14 servers record every round as a replay zip and publish them on a plain static file server (nginx directory listing). There is no API and no formal contract; the format is defined only by source code.

- Replay folder: `https://replays.rouny-ss14.com/replays/alamo/`
- **(verified live)** Rounds from every game server are filed under the `alamo/` folder. The real server is the `server_name` key inside the metadata. Round numbers come from one shared sequence. The `normandy/` folder only holds old files from 2024.
- **(verified live)** The `normandy` server runs admin events and custom scenarios (other ships, no xeno players, free-text endings). Its rounds classify as `Unclassified` and should not count toward the campaign.
- Layout: `<server>/<yyyy>/<mm>/<dd>/<yyyy>_<mm>_<dd>-<HH>_<MM>-round_<roundId>.zip`
- Example: `https://replays.rouny-ss14.com/replays/alamo/2026/12/16/2026_12_16-22_57-round_15965.zip`
- Filename regex: `(\d{4}_\d{2}_\d{2}-\d{2}_\d{2})-round_(\d+)\.zip`. The timestamp is the recording start, assumed UTC.

Each zip is about 700–800 MB. **Never download whole zips.** Everything needed is in one small file inside each zip: `_replay/replay_final.yml`. Read it with HTTP range requests (read the zip central directory from the end of the file, then fetch only that entry).

This technique is already used in production by an existing open-source project, **ReplayBrowser** (https://github.com/Simyon264/ReplayBrowser, deployed at https://replays.iterator.systems). Useful references in that repo:

- `Tools/unzip_http.py` — standalone MIT-licensed script that extracts one file from a remote zip over range requests.
- `ReplayBrowser/Services/ReplayParser/Providers/NginxProvider.cs` — how it crawls the nginx listing (fetch index HTML, follow links ending in `/`, queue links ending in `.zip`).
- `ReplayBrowser/Models/Ingested/YamlReplay.cs` and `YamlPlayer.cs` — the closest thing to a written schema.

**(verified live, 2026-12-17)** `replays.rouny-ss14.com` serves an open nginx directory index and honours range requests (`Accept-Ranges: bytes`). Reading the last 1.5 MiB of a zip is enough to extract both metadata files. The archive has `2025/` and `2026/` folders.

### 3.2 `replay_final.yml` fields

**(verified in source: RobustToolbox `ReplayConstants.cs`, RMC-14 `Content.Server/GameTicking/GameTicker.Replays.cs`)**

| Key | Meaning | Example |
|---|---|---|
| `roundId` | Round number | `15965` |
| `server_id` | Server identifier | |
| `server_name` | Server name | `alamo` |
| `gamemode` | Game mode title | `Distress Signal` |
| `maps` | List: ship first, then planet | `[Almayer, Shivas Snowball]` |
| `roundEndText` | Free text shown at round end (see 3.4) | |
| `roundEndPlayers` | List of character entries (see 3.3) | |
| `duration` | .NET TimeSpan | `02:11:16.2587904` |
| `endTime` | Server uptime at end, .NET TimeSpan, may include days | `2.15:43:45.1068936` |
| `endTick`, `fileCount`, `size`, `uncompressedSize` | Engine bookkeeping | |

A second file, `_replay/replay.yml`, holds start-of-recording data: `time` (UTC start), `engineVersion`, `buildForkId`, `buildForkVersion`. The fork version can be used to match a round to an RMC-14 commit.

### 3.3 `roundEndPlayers` entries

One entry per **character a player controlled** during the round (not one per account). **(verified in source: `Content.Shared/GameTicking/SharedGameTicker.cs`, `Content.Server/GameTicking/GameTicker.RoundFlow.cs`)**

| Key | Meaning |
|---|---|
| `playerGuid` | SS14 account GUID. Stable identity of the human player. |
| `playerOOCName` | Account username |
| `playerICName` | In-character name, e.g. `Greyson Quinn` or `Young Sentinel (RA-254-T)` |
| `jobPrototypes` | List of job IDs, e.g. `[CMRifleman]`, `[CMXenoRunner, CMXenoLarva, CMXenoRunner]` |
| `antagPrototypes` | Unused in RMC-14 in practice |
| `antag` | Boolean, unused in practice |
| `observer` | Boolean: this entry is a ghost/spectator |

Known quirks, measured on round 15965 (330 accounts, 559 entries):

- **Side is not a field.** Derive it from the job ID: any ID containing `Xeno` is hive; everything else is marine-side. Keep a lookup table for special cases: survivors (`CMSurvivor`, `RMCSurvivor…` — colonists on the planet), corporate roles (`CMLiaison`, `RMCWeYa…`), correspondents.
- **Xeno job lists accumulate.** The game adds a caste entry every time a player takes control of a xeno and never removes old ones. Duplicates occur (`[CMXenoRunner, CMXenoRunner]`). The **first** entry is the caste the player ended in; the rest is history, e.g. `[CMXenoRavager, CMXenoParasite, CMXenoRunner, CMXenoRavager]`. **(verified on real data against in-character names)**
- **One account has many entries per round**, especially xeno players who die and respawn. 56 of 330 accounts had more than one.
- **Parasites are noise.** `CMXenoParasite` was 190 of 559 entries. Filter or collapse them. `CMXenoLesserDrone` is similar.
- **About 16% of entries had an empty `jobPrototypes`** (88 of 559). **(verified on the raw file)** Every one of them has `observer: true`: they are spectators who never took a body. Exclude them from rosters. Entries with `observer: true` *and* a job (11 in that round) are players who ended the round as ghosts.
- **There is no per-character outcome.** No survived/died flag, no join time, no kills, no damage. This data does not exist anywhere public.

Sample job IDs seen: `CMRifleman`, `CMSquadLeader`, `CMFireteamLeader`, `CMHospitalCorpsman`, `CMCombatTech`, `CMSmartGunOperator`, `CMWeaponsSpecialist`, `CMMilitaryPolice`, `CMExecutiveOfficer`, `CMPilotDropship`, `CMDoctor`, `CMXenoQueen`, `RMCXenoKing`, `CMXenoRavager`, `CMXenoDrone`, `CMXenoDefender`, `CMXenoRunner`, `CMXenoSentinel`, `CMXenoPraetorian`, `CMXenoBoiler`, `CMXenoCrusher`.

### 3.4 `roundEndText` structure

Assembled in a fixed order. **(verified in source: `CMDistressSignalRuleSystem.RoundEnd.cs`, `RMCGameRuleExtrasSystem.cs`, `LinkAccountSystem.cs`)** The text contains markup tags like `[color=purple]…[/color]` and `[bold]…[/bold]`.

1. **Result sentence** (always present; see 3.5).
2. **Memorial**, optional: the line `In memoriam of our fallen soldiers:` followed by a comma-separated list of character names. This is **not** a casualty list: it contains only marines whose dog tags another player carried back and placed on a memorial.
3. **Medals**, optional: the line `Medal Awards:` then one line per medal in the form `{receiver} is awarded the {award}: '{description}' by {giver}`.
4. **Royal jellies** (the xeno equivalent), optional: the line `Royal Jelly Awards:` then lines in the same form.
5. **Supporter shoutouts**, optional: `Operation funded by {name}!` and `Hive established by {name}!`. These are Patreon credits. Ignore them.

### 3.5 Classifying the winner

There is no winner field. Classify by matching the result sentence. The game has seven outcomes (`DistressSignalRuleResult` enum) and nine sentences. **(verified)** Source of truth: `Resources/Locale/en-US/_RMC14/game-presets/distress-signal-preset.ftl`.

| Outcome | Side | Match on substring |
|---|---|---|
| `MajorMarineVictory` | Marines | `The last of the xenonids were purged` |
| `MajorMarineVictory` (queen-death timeout) | Marines | `With the queen eliminated, the xenonid hive collapses` |
| `MinorMarineVictory` | Marines | `The queen has been eliminated, and with her` |
| `MajorXenoVictory` | Xenos | `With no prey left to hunt` |
| `MinorXenoVictory` | Xenos | `eliminating the threat in orbit` |
| `MinorXenoVictory` (ship crash timeout) | Xenos | `All hands were lost` |
| `AllDied` | Draw | `Neither marines nor xenonids survived` |
| `SelfDestruct` | Draw | `The ship was scuttled by emergency reactor overload` |
| `None` | Unknown | `ARES 3.2 Log Error` |

Anything that matches none of these is an **admin event or custom round** (free text). Store it as `Unclassified` and exclude it from the campaign. In a sample of 32 recent rounds, one was unclassified.

Reference numbers from that 32-round sample (15–16 Dec 2026): xenos 20 wins, marines 11, unclassified 1. Planets seen: Shivas Snowball, LV-759 Hybrisa Prospera, Kutjevo Refinery, New Varadero Naval Base, LV-624 Lazarus Landing, LV-522 Chance's Claim, Fiorina Science Annex, LV-976 Sorokyne Strata, Trijent Dam, Solaris Ridge. Ships seen: Almayer, UNS Endeavour.

### 3.6 Keeping lookups in sync with the game

Sentences, job IDs and job display names change as the game is developed. Do not hardcode them permanently. Add a small sync job that periodically reads these paths from the public RMC-14 repository and rebuilds the lookup tables:

- `Resources/Locale/en-US/_RMC14/` — display text, including the result sentences.
- `Resources/Prototypes/_RMC14/Roles/` — job definitions. Xeno castes are in `Roles/Xeno/`; the rest are under `Roles/Jobs/` in subfolders `Marine`, `Survivor`, `Other`, `Factions` (response teams, ghost-bar roles) and `PVE`. The folder gives the side; the `name` field is a localisation key, and a job without one inherits it through `parent`.

Verified while building this: the folder is a better guide to the side than the job ID. ID-based rules counted ghost-bar and response-team roles as marines, inflating marine head counts by up to 32 in a round. Some jobs seen in replays are not in the public repository at all (server-private event roles), so ID-based rules must remain as a fallback.

### 3.7 Fallback source

If the direct route is blocked, ReplayBrowser's public API returns the same data already parsed:

- `GET https://replays.iterator.systems/api/Replay/{id}` → JSON with `roundId`, `serverName`, `date`, `duration`, `maps`, `gamemode`, `roundEndText`, `roundParticipants[] { playerGuid, username, players[] { playerIcName, jobPrototypes } }`. **(verified live)**
- `{id}` is that site's internal ID, not the round number. There is no list endpoint; IDs must be scraped from `https://replays.iterator.systems/search?server_id=rmc14&page=N` (HTML contains `id="r-<id>"`, 32 per page).
- It drops the `observer` flag and hides players who opted out there.

This is a third-party hobby site. Prefer the direct route; if this one is used, ask its maintainer first and rate-limit requests.

## 4. Architecture principles

1. **Store the raw file.** Keep every `replay_final.yml` verbatim (for example in a JSONB column). It is the source of truth.
2. **Derive everything else.** A processing step turns raw rounds into clean tables (winner, side, role, awards). It must be re-runnable over all stored raw data whenever lookups or rules change, without downloading anything again.
3. **The website only reads derived tables.** No parsing in the frontend.
4. **Campaign state is a pure function of the round history plus a rule set.** This allows replaying the whole history under different rules (see 6.4).
5. **Backfill first.** On first run, ingest all available history. Replays before 17 February 2024 lack the metadata file and can be skipped. How far back the RMC-14 host keeps files is **(unverified)**.
6. **Poll politely.** New rounds appear every 1–2 hours. Polling the directory listing every 10 minutes is plenty. Identify the crawler with a descriptive User-Agent.

A plain relational database is sufficient; **PostgreSQL** is the chosen default. Volume is tiny: about 16 rounds a day, a few hundred character entries each.

The rest of the stack (language, web framework, hosting) is not decided and is left to the implementer.

## 5. Features for version 1

### 5.1 Pages

1. **Home — planets.** A list of all planets, each with its campaign progress bar. Clicking a planet opens the rounds page filtered to that planet.
2. **Rounds.** A list of rounds with filters: by outcome, by winning side, by planet, plus date and server.
3. **Round (match) page.** Everything parsed from one replay: outcome, planet, ship, date, duration, effect on the planet's bar, roster split by side with character name and role, memorial names, medals and royal jellies.
4. **Character page.** One in-character name: rounds played, roles, side, awards received.
5. **Account / profile** (requires login, see 7): the logged-in player sees all characters tied to their account, and privacy settings.

### 5.2 Statistics

All of these are computable from the data in section 3:

- Daily match statistics: rounds per day, wins per faction per day, win rate over time.
- Per-planet and per-ship win rates and average round length.
- Which character played which role, per round and over time.
- Role and caste popularity.
- Medal and royal jelly leaderboards: most decorated characters, most frequent givers.
- Memorial wall: how often each character's tags were brought home.
- Player profile: rounds per side, favourite role, win rate per side.

### 5.3 Counting rule for players on both sides

A player can appear on both sides in one round (dies as a marine, respawns as a xeno). **Decision for v1: do not handle this specially.** Store one participation row per character entry, with its own role and side. How to count such players in win rates can be decided later without a schema change.

## 6. Campaign rules

Version 1 is intentionally simple: track wins and losses, show them as progress, announce a siege, reset.

### 6.1 Per-planet progress

- Each planet (map) has its own progress bar between two sides.
- A classified round on that planet moves its bar toward the winner. Major victories should move it more than minor ones. Draws and unclassified rounds do not move it.
- The round page shows the effect, e.g. "Major xeno victory — hive pushed 3% forward on Shivas Snowball".

### 6.2 Attacker and defender

In the game's story, colonists on a planet send a distress signal because xenos are taking it over. Two ideas to combine:

- **Decay toward humans.** A planet that is not played for a while slowly drifts back toward human control.
- **Assign an attacker per planet.** Split the planets into two halves using historical win rates: on planets where marines tend to win, xenos are the attackers; on planets where xenos tend to win, marines are the attackers. This gives each planet a hard fight for the attacker.

Do not label any planet until the backfill provides enough rounds per map; each planet gets only a handful of rounds per week. Re-evaluate the split each season.

### 6.3 Siege and reset

- When a planet's bar reaches a threshold, the site shows a notice that a siege "would happen here". In v1 this is display only.
- After that, the planet's progress resets (a new season for that planet).

### 6.4 Tuning by simulation

Exact weights, decay rate and thresholds are **not decided**. Build a way to run the full backfilled history through a rule set and inspect how the bars would have moved, then tune until planets change hands at a pleasant pace (for example a siege every week or two). Note that xenos currently win roughly two thirds of rounds, so an unweighted tally will slide one way; consider weighting wins against the expected win rate.

## 7. Accounts and privacy

- **Login with the Space Station 14 account** using OpenID Connect, as ReplayBrowser does **(verified in its `Startup.cs`)**: authority `https://account.spacestation14.com/`, authorization-code flow, scopes `openid profile`. A client ID and secret are obtained from the developer page of an SS14 account (`https://account.spacestation14.com/Identity/Account/Manage/Developer`). Whether registration needs approval is **(unverified)**.
- After login, the user-ID claim is the player's account GUID. It equals `playerGuid` in the replays, so linking a user to their characters is a direct lookup. The site never sees the password.
- **Opt-out:** a logged-in player can switch on a setting that hides their characters and account name from public pages. The player still sees their own data.
- **Decision:** there is no opt-out mechanism for players who never log in. Hiding requires logging in and switching it on.
- Open point: whether a hidden player appears as "Redacted" on a round roster or is omitted (affects side counts).

## 8. Visual design

The site should look like a **confrontation between two sides**, built around two main colours.

Three themes:

- **Marine theme:** a military report or briefing terminal. Space/hi-tech feel, maps, readouts.
- **Xeno theme:** dark, organic, alien. Stylised for the hive.
- **Neutral theme:** the default, showing both sides against each other, e.g. a split layout with one colour per side and tug-of-war progress bars.

A logged-in player could default to the theme of the side they play most. Take inspiration from the genre, but do not copy art, logos or UI assets from other games.

## 9. Data model (starting point)

| Entity | Key fields |
|---|---|
| **RawReplay** | source URL (unique), fetched-at, raw YAML/JSON, fork version |
| **Round** | round ID, server, start date, duration, planet, ship, gamemode, outcome enum, winning side, classified flag |
| **Account** | GUID (primary key), latest username, hidden flag |
| **Character** | account GUID, in-character name |
| **Participation** | round, character, job ID list, final job, side (marine / xeno / survivor / other / unknown), observer flag |
| **Award** | round, type (medal / jelly), receiver name, giver name, award name, citation text |
| **MemorialEntry** | round, character name |
| **Planet** | name, attacking side, current progress, season |
| **CampaignEvent** | planet, round, delta, resulting progress, rule-set version (append-only log) |
| **JobLookup** | job ID, display name, side, hidden-by-default flag (parasites etc.) — synced from the RMC-14 repo |
| **OutcomeLookup** | match substring, outcome enum, side — synced from the RMC-14 repo |

Notes:

- Round IDs are unique per server, not globally. Use (server, round ID) as the natural key.
- Xeno in-character names change as the xeno evolves (`Young Runner (RA-545-T)`); the stable part is the tag in brackets. Character identity for xenos needs thought; marines have stable names.
- Awards and memorial entries reference characters by name only; link them to a Participation in the same round by name match where possible.

## 10. Out of scope for version 1

- Any change to the game or its repository.
- Sieges or campaign state affecting actual gameplay or map selection.
- Combat statistics (kills, damage, survival). The data does not exist.
- Parsing the full replay contents.
- Players choosing or pledging to a faction on the site.

## 11. Later: proposal to the game maintainers

Once the site has an audience, the smallest useful upstream change is one line: write the result enum into the replay metadata next to `roundEndText` (for example `result: MajorXenoVictory`). The game already adds its own keys to that file in `GameTicker.Replays.cs`. This would remove the need for sentence matching. Larger ideas (campaign-driven map selection, real siege rounds) come after that.

## 12. Open questions

1. Does `replays.rouny-ss14.com` allow directory listing and range requests? How far back does it keep replays?
2. Why do about 16% of character entries have no job? Does the `observer` flag explain them?
3. Campaign numbers: weight of major vs minor wins, decay rate, siege threshold, season length.
4. How to identify a xeno "character" across rounds, given that names are generated.
5. Hidden players on round rosters: "Redacted" or omitted?
6. Technology stack and hosting.
7. Does registering an OpenID Connect client with the SS14 account server need approval?
