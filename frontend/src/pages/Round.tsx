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
            <dd>{r.planet ? <Link to={`/rounds?planet=${encodeURIComponent(r.planet)}`}>{r.planet}</Link> : "—"}</dd>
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
          <JobGroups entries={extras} />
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
                {r.memorial.map((name, i) => (
                  <li key={i}>{name}</li>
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
      {entries.length === 0 ? <p className="empty">Nobody on this side.</p> : <JobGroups entries={entries} />}
    </section>
  );
}

/** Characters grouped by job, biggest groups first. */
function JobGroups({ entries }: { entries: RosterEntry[] }) {
  const groups = useMemo(() => {
    const map = new Map<string, RosterEntry[]>();
    for (const e of entries) {
      const list = map.get(e.job);
      if (list) list.push(e);
      else map.set(e.job, [e]);
    }
    return [...map.entries()].sort((a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0]));
  }, [entries]);
  return (
    <div className="jobs">
      {groups.map(([job, list]) => (
        <div key={job} className="job">
          <h4>
            {jobName(job, list[0].jobName)} <span className="job-n">{list.length}</span>
          </h4>
          <ul>
            {list.map((e, i) => (
              <li key={i}>
                {e.characterId ? <Link to={`/characters/${e.characterId}`}>{e.name}</Link> : <span className="muted">{e.name}</span>}
              </li>
            ))}
          </ul>
        </div>
      ))}
    </div>
  );
}

export function AwardItem({ award: a }: { award: Award }) {
  return (
    <li className={`award award-${a.kind}`}>
      <p className="award-name">{a.name}</p>
      <p className="award-to">
        {a.receiver} <span className="muted">from {a.giver}</span>
      </p>
      {a.citation && <blockquote>{a.citation}</blockquote>}
    </li>
  );
}
