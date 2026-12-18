import { PlanetLink } from "../components/PlanetLink";
import { useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { motion } from "motion/react";
import { api, type Award, type RosterEntry, type Side } from "../api";
import { useApi } from "../useApi";
import { dateTime, duration, jobName, outcomeLabel, sideLabel, winnerLabel } from "../format";
import { Pending } from "../components/Notice";

export function Round() {
  const { server = "", roundId = "" } = useParams();
  const state = useApi((s) => api.round(server, roundId, s), [server, roundId]);
  const [showMinor, setShowMinor] = useState(false);

  const r = state.data;
  const bySide = useMemo(() => {
    const groups: Record<Side, RosterEntry[]> = { marine: [], xeno: [], survivor: [], other: [], unknown: [] };
    for (const e of r?.roster ?? []) groups[e.side].push(e);
    return groups;
  }, [r]);

  if (!r) return <Pending state={state} what="round" />;

  const minorCount = r.roster.filter((e) => e.minor).length;
  const extras = [...bySide.survivor, ...bySide.other, ...bySide.unknown];

  return (
    <>
      <p className="crumbs">
        <Link to="/rounds">Rounds</Link> / #{r.roundId}
      </p>

      <motion.section
        className={`verdict verdict-${r.winner}`}
        initial={{ opacity: 0, scale: 0.98 }}
        animate={{ opacity: 1, scale: 1 }}
        transition={{ duration: 0.3 }}
      >
        <p className="verdict-kicker">
          Round #{r.roundId} · {r.server}
        </p>
        <h1>{outcomeLabel(r.outcome)}</h1>
        {r.resultText && <p className="verdict-text">{r.resultText}</p>}
        <dl className="facts">
          <div>
            <dt>Planet</dt>
            <dd>
              {r.planet ? (
                <>
                  <PlanetLink planet={r.planet} />{" "}
                  <Link to={`/rounds?planet=${encodeURIComponent(r.planet)}`} className="small">
                    all rounds here
                  </Link>
                </>
              ) : (
                "—"
              )}
            </dd>
          </div>
          <div>
            <dt>Ship</dt>
            <dd>{r.ship || "—"}</dd>
          </div>
          <div>
            <dt>Started</dt>
            <dd>{dateTime(r.startedAt)}</dd>
          </div>
          <div>
            <dt>Length</dt>
            <dd>{duration(r.durationSeconds)}</dd>
          </div>
          <div>
            <dt>Winner</dt>
            <dd>{winnerLabel[r.winner]}</dd>
          </div>
        </dl>
      </motion.section>

      <div className="section-head">
        <h2>Roster</h2>
        {minorCount > 0 && (
          <label className="check">
            <input type="checkbox" checked={showMinor} onChange={(e) => setShowMinor(e.target.checked)} />
            Show parasites, larvae and lesser drones ({minorCount})
          </label>
        )}
      </div>
      <div className="versus">
        <SidePanel side="marine" players={r.marinePlayers} entries={bySide.marine} showMinor={showMinor} />
        <SidePanel side="xeno" players={r.xenoPlayers} entries={bySide.xeno} showMinor={showMinor} />
      </div>
      {extras.length > 0 && (
        <section className="panel">
          <h3>Survivors, civilians and corporate</h3>
          <Hierarchy entries={extras} layout="mixed" />
        </section>
      )}
      <p className="muted small">
        {r.spectators} {r.spectators === 1 ? "player" : "players"} only watched this round. A player who died and came back as
        another character appears once per character.
      </p>

      {(r.awards.length > 0 || r.memorial.length > 0) && (
        <div className="honours">
          {r.awards.length > 0 && (
            <section className="panel">
              <h2>Awards</h2>
              <ul className="awards">
                {r.awards.map((a, i) => (
                  <AwardItem key={i} award={a} />
                ))}
              </ul>
            </section>
          )}
          {r.memorial.length > 0 && (
            <section className="panel">
              <h2>Memorial</h2>
              <p className="muted small">Marines whose dog tags were brought back to the ship.</p>
              <ul className="memorial">
                {r.memorial.map((m, i) => (
                  <li key={i}>
                    <PersonLink name={m.name} id={m.characterId} />
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      )}

      <p className="muted small">
        Source:{" "}
        <a href={r.replayUrl} rel="noreferrer">
          replay file
        </a>{" "}
        (about 800 MB, opens in the game launcher).
      </p>
    </>
  );
}

function SidePanel(props: { side: "marine" | "xeno"; players: number; entries: RosterEntry[]; showMinor: boolean }) {
  const entries = props.showMinor ? props.entries : props.entries.filter((e) => !e.minor);
  return (
    <section className={`panel side side-${props.side}`}>
      <header className="side-head">
        <h3>{sideLabel[props.side]}</h3>
        <span className="side-count">
          {props.players} {props.players === 1 ? "player" : "players"}
        </span>
      </header>
      {entries.length === 0 ? <p className="empty">Nobody on this side.</p> : <Hierarchy entries={entries} layout={props.side} />}
    </section>
  );
}

interface JobGroup {
  label: string;
  rank: number;
  /** Playtime needed to unlock the job, in seconds. */
  unlock: number;
  list: RosterEntry[];
}
interface Section {
  title: string;
  order: number;
  jobs: JobGroup[];
  count: number;
}

const TIER_TITLE: Record<number, string> = { 4: "Rulers", 3: "Tier 3", 2: "Tier 2", 1: "Tier 1", 0: "Tier 0" };

/** Which section of the hierarchy an entry belongs to, and where that section sorts (higher first). */
function sectionOf(e: RosterEntry, layout: "marine" | "xeno" | "mixed"): { title: string; order: number } {
  if (layout === "xeno") return { title: TIER_TITLE[e.tier] ?? "Other", order: e.tier };
  if (layout === "mixed") return { title: sideLabel[e.side], order: 0 };
  const dept = e.department || "Other";
  // Command leads, the fighting squads follow, the rest sort by their head's authority.
  return { title: dept, order: dept === "Command" ? 1000 : dept === "Marines" ? 999 : dept === "Other" ? -1 : 0 };
}

function buildSections(entries: RosterEntry[], layout: "marine" | "xeno" | "mixed"): Section[] {
  const sections = new Map<string, Section & { jobMap: Map<string, JobGroup> }>();
  for (const e of entries) {
    const { title, order } = sectionOf(e, layout);
    let sec = sections.get(title);
    if (!sec) sections.set(title, (sec = { title, order, jobs: [], count: 0, jobMap: new Map() }));
    // Jobs are ordered by chain of command, then by the playtime needed to unlock them.
    // Variants of one role (a rifleman with a different weapon) share a display name and are counted together.
    const label = jobName(e.job, e.jobName);
    let group = sec.jobMap.get(label);
    if (!group) sec.jobMap.set(label, (group = { label, rank: e.authority, unlock: e.unlockSeconds, list: [] }));
    group.rank = Math.max(group.rank, e.authority);
    group.unlock = Math.max(group.unlock, e.unlockSeconds);
    group.list.push(e);
    sec.count++;
  }
  const out = [...sections.values()].map((sec) => {
    const jobs = [...sec.jobMap.values()].sort((a, b) => b.rank - a.rank || b.unlock - a.unlock || b.list.length - a.list.length || a.label.localeCompare(b.label));
    // Within a job: most experienced first (xeno rank words), then by name.
    for (const j of jobs) j.list.sort((a, b) => b.rankLevel - a.rankLevel || a.name.localeCompare(b.name));
    // Departments without a fixed place sort by their most senior member.
    const order = sec.order === 0 && layout === "marine" ? Math.max(...jobs.map((j) => j.rank)) : sec.order;
    return { title: sec.title, order, jobs, count: sec.count };
  });
  return out.sort((a, b) => b.order - a.order || b.count - a.count || a.title.localeCompare(b.title));
}

/** Who leads the side: the queen or king for the hive, the most senior Command officer for marines. */
function leaders(entries: RosterEntry[], layout: "marine" | "xeno" | "mixed"): RosterEntry[] {
  if (layout === "xeno") {
    // A queen who died and returned has two entries; a hive can also have had several queens in one round.
    const seen = new Set<number>();
    return entries.filter((e) => {
      if (e.tier !== 4 || e.minor) return false;
      if (e.characterId && seen.has(e.characterId)) return false;
      if (e.characterId) seen.add(e.characterId);
      return true;
    });
  }
  if (layout !== "marine") return [];
  const command = entries.filter((e) => e.department === "Command" && e.authority > 0);
  const top = Math.max(0, ...command.map((e) => e.authority));
  return command.filter((e) => e.authority === top);
}

function NameLink({ entry: e }: { entry: RosterEntry }) {
  return e.characterId ? <Link to={`/characters/${e.characterId}`}>{e.name}</Link> : <span className="muted">{e.name}</span>;
}

/**
 * A side's roster as a hierarchy: who leads, an index of every job with its
 * head count (click one to show only that job), then the names by section.
 */
function Hierarchy({ entries, layout }: { entries: RosterEntry[]; layout: "marine" | "xeno" | "mixed" }) {
  const sections = useMemo(() => buildSections(entries, layout), [entries, layout]);
  const lead = useMemo(() => leaders(entries, layout), [entries, layout]);
  const [focus, setFocus] = useState<string | null>(null);
  // The focused job may vanish when the minor-castes box is unticked.
  const active = focus && sections.some((s) => s.jobs.some((j) => j.label === focus)) ? focus : null;
  const shown = active
    ? sections.map((s) => ({ ...s, jobs: s.jobs.filter((j) => j.label === active) })).filter((s) => s.jobs.length > 0)
    : sections;

  return (
    <div className="hier">
      {lead.length > 0 && (
        <p className="lead-line">
          <span className="lead-label">{layout === "xeno" ? "Led by" : "Commanded by"}</span>{" "}
          {lead.map((e, i) => (
            <span key={i}>
              {i > 0 && ", "}
              <NameLink entry={e} />
              {layout === "marine" && <span className="muted"> ({jobName(e.job, e.jobName)})</span>}
            </span>
          ))}
        </p>
      )}

      <div className="job-index" role="group" aria-label="Jobs on this side. Select one to show only that job.">
        {sections.map((s) => (
          <div key={s.title} className="job-index-row">
            <span className="job-index-title">
              {s.title} <span className="job-n">{s.count}</span>
            </span>
            <span className="job-index-chips">
              {s.jobs.map((j) => (
                <button
                  key={j.label}
                  type="button"
                  className="job-chip"
                  aria-pressed={active === j.label}
                  title={j.unlock > 0 ? `Requires ${Math.round(j.unlock / 3600)} h of playtime` : undefined}
                  onClick={() => setFocus(active === j.label ? null : j.label)}
                >
                  {j.label} <b>{j.list.length}</b>
                </button>
              ))}
            </span>
          </div>
        ))}
      </div>

      {active && (
        <p className="small">
          Showing only {active}.{" "}
          <button type="button" className="link-btn" onClick={() => setFocus(null)}>
            Show everyone
          </button>
        </p>
      )}

      <details className="names" open>
        <summary>{active ? `${active}: names` : "Names"}</summary>
        {shown.map((s) => (
          <div key={s.title} className="hier-section">
            <h4 className="hier-title">{s.title}</h4>
            <div className="jobs">
              {s.jobs.map((j) => (
                <div key={j.label} className="job">
                  <h5>
                    {j.label} <span className="job-n">{j.list.length}</span>
                  </h5>
                  <ul>
                    {j.list.map((e, i) => (
                      <li key={i}>
                        <NameLink entry={e} />
                      </li>
                    ))}
                  </ul>
                </div>
              ))}
            </div>
          </div>
        ))}
      </details>
    </div>
  );
}

export function AwardItem({ award: a }: { award: Award }) {
  return (
    <li className={`award award-${a.kind}`}>
      <p className="award-name">{a.name}</p>
      <p className="award-to">
        <PersonLink name={a.receiver} id={a.receiverId} />{" "}
        <span className="muted">
          from <PersonLink name={a.giver} id={a.giverId} />
        </span>
      </p>
      {a.citation && <blockquote>{a.citation}</blockquote>}
    </li>
  );
}

/** A name that links to its character page when one is known. */
export function PersonLink({ name, id }: { name: string; id?: number }) {
  return id ? <Link to={`/characters/${id}`}>{name}</Link> : <>{name}</>;
}
