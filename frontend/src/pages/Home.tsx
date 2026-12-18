import { Link } from "react-router-dom";
import { motion } from "motion/react";
import { api, type Campaign, type DailyStats, type PlanetStats, type Scope } from "../api";
import { PlanetLink } from "../components/PlanetLink";
import { useApi } from "../useApi";
import { ago, duration, shortDay } from "../format";
import { SplitBar } from "../components/SplitBar";
import { Pending } from "../components/Notice";
import { RoundRow, RoundTable } from "../components/RoundRow";

/** The front page. "current" counts rounds since the last siege ended; "total" counts all. */
export function Home({ scope }: { scope: Scope }) {
  const planets = useApi((s) => api.planets(scope, s), [scope]);
  const daily = useApi((s) => api.daily(14, scope, s), [scope]);
  const campaign = useApi((s) => api.campaign(s), []);
  const latest = useApi((s) => api.rounds({ limit: 6 }, s), []);

  const pending = <Pending state={planets} what="page" />;
  if (!planets.data) return pending;

  const marine = planets.data.reduce((n, p) => n + p.marineWins, 0);
  const xeno = planets.data.reduce((n, p) => n + p.xenoWins, 0);
  const rounds = planets.data.reduce((n, p) => n + p.rounds, 0);

  return (
    <>
      <section className="front" aria-labelledby="front-title">
        <div className="front-sides">
          <div className="front-side front-side-marine">
            <span className="front-name">Marines</span>
            <span className="front-num">{marine}</span>
            <span className="front-cap">rounds won</span>
          </div>
          <h1 id="front-title" className="front-title">
            {scope === "current" ? "The front line" : "The whole war"}
          </h1>
          <div className="front-side front-side-xeno">
            <span className="front-name">Hive</span>
            <span className="front-num">{xeno}</span>
            <span className="front-cap">rounds won</span>
          </div>
        </div>
        <SplitBar marine={marine} xeno={xeno} size="lg" counts={false} />
        <p className="front-note">
          {rounds} rounds {scope === "current" ? periodText(campaign.data) : "on record"} across {planets.data.length} planets.{" "}
          {scope === "current" ? <Link to="/all-time">See all time</Link> : <Link to="/">See the current war</Link>}
        </p>
      </section>

      {daily.data && daily.data.length > 1 && <DailyStrip days={daily.data} />}

      <section aria-labelledby="planets-title">
        <div className="section-head">
          <h2 id="planets-title">Planets</h2>
          <p className="muted">
            {scope === "current"
              ? "Win record per planet in the current period. Campaign progress will replace these bars once the rules are in."
              : "Win record per planet over every recorded round."}
          </p>
        </div>
        {planets.data.length === 0 ? (
          <p className="empty">
            {scope === "current" ? "No rounds have been played since the last siege ended." : "No rounds have been recorded yet."}
          </p>
        ) : (
          <motion.ul
            className="planet-grid"
            initial="hidden"
            animate="show"
            variants={{ show: { transition: { staggerChildren: 0.04 } } }}
          >
            {planets.data.map((p) => (
              <PlanetCard key={p.planet} planet={p} />
            ))}
          </motion.ul>
        )}
      </section>

      <section aria-labelledby="latest-title">
        <div className="section-head">
          <h2 id="latest-title">Latest rounds</h2>
          <Link to="/rounds" className="more">
            All rounds
          </Link>
        </div>
        {latest.data ? (
          <RoundTable>
            {latest.data.rounds.map((r) => (
              <RoundRow key={`${r.server}-${r.roundId}`} round={r} />
            ))}
          </RoundTable>
        ) : (
          <Pending state={latest} what="list" />
        )}
      </section>
    </>
  );
}

/** Says what the current period counts from. */
function periodText(c: Campaign | undefined): string {
  if (!c) return "in the current period";
  if (c.lastSiege) return `since the siege of ${c.lastSiege.planet} ended on ${shortDay(c.lastSiege.endedAt.slice(0, 10))}`;
  if (c.since) return `since ${shortDay(c.since.slice(0, 10))}, with no siege yet`;
  return "on record, with no siege yet";
}

function PlanetCard({ planet: p }: { planet: PlanetStats }) {
  const lead =
    p.marineWins + p.xenoWins === 0
      ? "none"
      : p.marineWins === p.xenoWins
        ? "contested"
        : p.marineWins > p.xenoWins
          ? "marine"
          : "xeno";
  const leadText = { none: "No decided rounds", contested: "Contested", marine: "Marines lead", xeno: "Hive leads" }[lead];
  return (
    <motion.li variants={{ hidden: { opacity: 0, y: 12 }, show: { opacity: 1, y: 0 } }}>
      <div className={`planet planet-${lead}`}>
        <div className="planet-head">
          <h3>
            <PlanetLink planet={p.planet} />
          </h3>
          <span className={`planet-lead planet-lead-${lead}`}>
            {leadText}
          </span>
        </div>
        <SplitBar marine={p.marineWins} xeno={p.xenoWins} />
        <dl className="planet-meta">
          <div>
            <dt>Rounds</dt>
            <dd>{p.rounds}</dd>
          </div>
          <div>
            <dt>Avg length</dt>
            <dd>{duration(p.avgDurationSeconds)}</dd>
          </div>
          <div>
            <dt>Last fought</dt>
            <dd>{p.lastPlayedAt ? ago(p.lastPlayedAt) : "—"}</dd>
          </div>
        </dl>
        <Link to={`/rounds?planet=${encodeURIComponent(p.planet)}`} className="more">
          Rounds on this planet
        </Link>
      </div>
    </motion.li>
  );
}

/** Wins per day for both sides, as mirrored columns around a shared baseline. */
function DailyStrip({ days }: { days: DailyStats[] }) {
  const max = Math.max(1, ...days.map((d) => Math.max(d.marineWins, d.xenoWins)));
  return (
    <section className="daily" aria-labelledby="daily-title">
      <div className="section-head">
        <h2 id="daily-title">Daily wins</h2>
        <p className="muted">
          <span className="key key-marine" /> Marines above, <span className="key key-xeno" /> hive below. Days in UTC.
        </p>
      </div>
      <ol className="daily-chart">
        {days.map((d, i) => (
          <li key={d.day} title={`${shortDay(d.day)}: marines ${d.marineWins}, xenos ${d.xenoWins}, ${d.rounds} rounds`}>
            <span className="daily-val c-marine">{d.marineWins}</span>
            <div className="daily-half daily-half-top">
              <motion.div
                className="daily-bar daily-bar-marine"
                initial={{ height: 0 }}
                animate={{ height: `${(d.marineWins / max) * 100}%` }}
                transition={{ delay: 0.03 * i, duration: 0.4 }}
              />
            </div>
            <div className="daily-half daily-half-bottom">
              <motion.div
                className="daily-bar daily-bar-xeno"
                initial={{ height: 0 }}
                animate={{ height: `${(d.xenoWins / max) * 100}%` }}
                transition={{ delay: 0.03 * i, duration: 0.4 }}
              />
            </div>
            <span className="daily-val c-xeno">{d.xenoWins}</span>
            <span className="daily-day">{shortDay(d.day)}</span>
          </li>
        ))}
      </ol>
    </section>
  );
}
