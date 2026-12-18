// Types and calls for the backend's JSON API (see backend/internal/store/queries.go).

export type Winner = "marine" | "xeno" | "draw" | "unknown";
export type Side = "marine" | "xeno" | "survivor" | "other" | "unknown";

export interface RoundSummary {
  server: string;
  roundId: number;
  startedAt: string;
  durationSeconds: number;
  ship: string;
  planet: string;
  outcome: string;
  winner: Winner;
  marinePlayers: number;
  xenoPlayers: number;
}

export interface RosterEntry {
  characterId?: number;
  name: string;
  job: string;
  /** Display name from the game files; absent for jobs the game repo does not list. */
  jobName?: string;
  jobHistory: string[];
  /** Marine department from the game files, e.g. "Medbay". */
  department?: string;
  /** Marine chain-of-command level; higher outranks lower. */
  authority: number;
  /** Playtime the job requires before it can be taken, in seconds. */
  unlockSeconds: number;
  /** Orders xenos by the rank word in their name (Apex highest); 0 when there is none. */
  rankLevel: number;
  /** Xeno tier 0-3, 4 for queen and king, -1 when unknown. */
  tier: number;
  side: Side;
  minor: boolean;
  hidden: boolean;
}

export interface Award {
  kind: "medal" | "jelly";
  receiver: string;
  name: string;
  citation: string;
  giver: string;
  /** Character pages, when the name could be matched to the round's roster and is not hidden. */
  receiverId?: number;
  giverId?: number;
}

export interface RoundDetail extends RoundSummary {
  gamemode: string;
  resultText: string;
  spectators: number;
  replayUrl: string;
  roster: RosterEntry[];
  awards: Award[];
  memorial: { name: string; characterId?: number }[];
}

/** "current" counts rounds since the last siege ended; "total" counts all. */
export type Scope = "current" | "total";

export interface Campaign {
  /** When the current period began; null when it covers every recorded round. */
  since: string | null;
  lastSiege: { planet: string; startedAt: string; endedAt: string; winner?: string } | null;
}

export interface PlanetStats {
  planet: string;
  rounds: number;
  marineWins: number;
  xenoWins: number;
  draws: number;
  unclassified: number;
  avgDurationSeconds: number;
  lastPlayedAt: string | null;
}

export interface DailyStats {
  day: string;
  rounds: number;
  marineWins: number;
  xenoWins: number;
  draws: number;
}

export interface CharacterHit {
  id: number;
  name: string;
  rounds: number;
}

export interface CharacterRound extends RoundSummary {
  job: string;
  /** Display name from the game files; absent for jobs the game repo does not list. */
  jobName?: string;
  /** The name the character carried in that round; differs per round for xenos. */
  name: string;
  /** Other bodies of the same character in that round (a xeno that died and returned). */
  also?: { name: string; job: string; jobName?: string }[];
  side: Side;
  won: boolean | null;
}

export interface CharacterDetail {
  id: number;
  name: string;
  /** True for a xeno tag: `name` is a label like "SE-###-V" covering every round with that tag. */
  xeno: boolean;
  rounds: CharacterRound[];
  awards: Award[];
  timesOnMemorial: number;
}

export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message);
  }
}

async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(path, { signal, headers: { Accept: "application/json" } });
  if (!res.ok) {
    let message = res.statusText;
    try {
      message = (await res.json()).error ?? message;
    } catch {
      // not JSON: keep the status text
    }
    throw new ApiError(res.status, message);
  }
  return res.json() as Promise<T>;
}

async function send(method: string, path: string, body?: unknown): Promise<void> {
  const res = await fetch(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) {
    let message = res.statusText;
    try {
      message = (await res.json()).error ?? message;
    } catch {
      // not JSON: keep the status text
    }
    throw new ApiError(res.status, message);
  }
}

export interface OwnCharacter {
  id: number;
  name: string;
  rounds: number;
  lastPlayedAt: string | null;
}

/** The visitor's own state. The profile fields are present only when logged in. */
export interface Me {
  loginEnabled: boolean;
  devLogin?: boolean;
  loggedIn: boolean;
  username?: string;
  hidden?: boolean;
  characters?: OwnCharacter[];
}

export interface RoundFilter {
  planet?: string;
  winner?: string;
  outcome?: string;
  server?: string;
  limit?: number;
  offset?: number;
}

export const api = {
  campaign: (s?: AbortSignal) => get<Campaign>("/api/campaign", s),
  planets: (scope: Scope, s?: AbortSignal) =>
    get<{ planets: PlanetStats[] }>(`/api/planets?scope=${scope}`, s).then((r) => r.planets),
  daily: (days: number, scope: Scope, s?: AbortSignal) =>
    get<{ days: DailyStats[] }>(`/api/stats/daily?days=${days}&scope=${scope}`, s).then((r) => r.days),
  rounds: (f: RoundFilter, s?: AbortSignal) => {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v !== undefined && v !== "") q.set(k, String(v));
    return get<{ total: number; rounds: RoundSummary[] }>(`/api/rounds?${q}`, s);
  },
  round: (server: string, id: string, s?: AbortSignal) =>
    get<RoundDetail>(`/api/rounds/${encodeURIComponent(server)}/${encodeURIComponent(id)}`, s),
  searchCharacters: (q: string, s?: AbortSignal) =>
    get<{ characters: CharacterHit[] }>(`/api/characters?q=${encodeURIComponent(q)}`, s).then((r) => r.characters),
  character: (id: string, s?: AbortSignal) => get<CharacterDetail>(`/api/characters/${encodeURIComponent(id)}`, s),
  me: (s?: AbortSignal) => get<Me>("/api/me", s),
  setHidden: (hidden: boolean) => send("PUT", "/api/me/hidden", { hidden }),
  logout: () => send("POST", "/api/auth/logout"),
  devLogin: (username: string) => send("POST", "/api/auth/dev-login", { username }),
};
