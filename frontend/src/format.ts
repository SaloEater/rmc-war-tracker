import type { Side, Winner } from "./api";

export function duration(seconds: number): string {
  const h = Math.floor(seconds / 3600);
  const m = Math.round((seconds % 3600) / 60);
  return h > 0 ? `${h}h ${String(m).padStart(2, "0")}m` : `${m}m`;
}

const dateFmt = new Intl.DateTimeFormat(undefined, {
  day: "numeric",
  month: "short",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
});
const dayFmt = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short", timeZone: "UTC" });

export const dateTime = (iso: string) => dateFmt.format(new Date(iso));
export const shortDay = (day: string) => dayFmt.format(new Date(day + "T00:00:00Z"));

export function ago(iso: string, now = Date.now()): string {
  const mins = Math.max(0, Math.round((now - new Date(iso).getTime()) / 60000));
  if (mins < 60) return `${mins} min ago`;
  const hours = Math.round(mins / 60);
  if (hours < 48) return `${hours} h ago`;
  return `${Math.round(hours / 24)} days ago`;
}

const OUTCOMES: Record<string, string> = {
  MajorMarineVictory: "Major marine victory",
  MinorMarineVictory: "Minor marine victory",
  MajorXenoVictory: "Major xeno victory",
  MinorXenoVictory: "Minor xeno victory",
  AllDied: "Mutual destruction",
  SelfDestruct: "Ship scuttled",
  None: "No result recorded",
  Unclassified: "Special event",
};
export const OUTCOME_KEYS = Object.keys(OUTCOMES);
export const outcomeLabel = (o: string) => OUTCOMES[o] ?? o;

export const winnerLabel: Record<Winner, string> = {
  marine: "Marines",
  xeno: "Xenos",
  draw: "Draw",
  unknown: "No winner",
};

export const sideLabel: Record<Side, string> = {
  marine: "Marines",
  xeno: "Hive",
  survivor: "Survivors",
  other: "Civilians and corporate",
  unknown: "Unknown",
};

/**
 * Display name of a job: the game's own name when the API has it, otherwise
 * a readable form of the prototype ID ("CMXenoRavager" becomes "Ravager").
 */
export function jobName(id: string, name?: string): string {
  if (name) return name;
  if (!id) return "Unknown";
  const bare = id.replace(/^(CM|RMC)/, "").replace(/^Xeno(?=[A-Z])/, "");
  return bare
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/([A-Z]+)([A-Z][a-z])/g, "$1 $2")
    .replace(/\bLV (\d)/g, "LV-$1");
}

/** Share of decided rounds won by marines, 0..1, or null when nothing is decided. */
export function marineShare(marineWins: number, xenoWins: number): number | null {
  const decided = marineWins + xenoWins;
  return decided === 0 ? null : marineWins / decided;
}
