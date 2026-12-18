import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api";
import { useApi } from "../useApi";
import { jobName } from "../format";
import type { CharacterRound } from "../api";
import { Pending } from "../components/Notice";
import { RoundRow, RoundTable } from "../components/RoundRow";
import { SplitBar } from "../components/SplitBar";
import { AwardItem } from "./Round";

export function Character() {
  const { id = "" } = useParams();
  const state = useApi((s) => api.character(id, s), [id]);
  const c = state.data;
  // The role whose rounds are shown; remembered per character so it resets on another page.
  const [filter, setFilter] = useState<{ id: string; job: string } | null>(null);
  if (!c) return <Pending state={state} what="character" />;

  const won = c.rounds.filter((r) => r.won === true).length;
  const lost = c.rounds.filter((r) => r.won === false).length;
  const jobs = new Map<string, number>();
  const names = new Map<string, string | undefined>();
  // Every body counts, including a second one in the same round.
  for (const r of c.rounds) {
    for (const e of [r, ...(r.also ?? [])]) {
      jobs.set(e.job, (jobs.get(e.job) ?? 0) + 1);
      names.set(e.job, e.jobName);
    }
  }
  const topJobs = [...jobs.entries()].sort((a, b) => b[1] - a[1]);
  const side = c.rounds[0]?.side ?? "unknown";
  const role = filter && filter.id === id && jobs.has(filter.job) ? filter.job : null;
  // A round counts if any of the character's bodies in it had the role.
  const rounds = role ? c.rounds.filter((r) => r.job === role || r.also?.some((e) => e.job === role)) : c.rounds;

  return (
    <>
      <p className="crumbs">
        <Link to="/characters">Characters</Link> / {c.name}
      </p>
      <section className={`dossier dossier-${side}`}>
        <h1>{c.name}</h1>
        {c.xeno && (
          <p className="muted">
            Xeno tag. Every round this player's xeno carried it; the number in the name changes each round.
          </p>
        )}
        <dl className="facts">
          <div>
            <dt>Rounds</dt>
            <dd>{c.rounds.length}</dd>
          </div>
          <div>
            <dt>Won</dt>
            <dd>{won}</dd>
          </div>
          <div>
            <dt>Lost</dt>
            <dd>{lost}</dd>
          </div>
          <div>
            <dt>Awards</dt>
            <dd>{c.awards.length}</dd>
          </div>
          <div>
            <dt>On the memorial</dt>
            <dd>{c.timesOnMemorial}</dd>
          </div>
        </dl>
        {topJobs.length > 0 && (
          <div className="roles-block">
            <h2>{c.xeno ? "Castes played" : "Roles played"}</h2>
            <ul className="roles">
              {topJobs.map(([job, n]) => (
                <li key={job}>
                  <button
                    type="button"
                    className="job-chip"
                    aria-pressed={role === job}
                    onClick={() => setFilter(role === job ? null : { id, job })}
                  >
                    {jobName(job, names.get(job))} <b>{n}</b>
                  </button>
                </li>
              ))}
            </ul>
          </div>
        )}
      </section>

      {won + lost > 0 && (
        <section className="panel">
          <h2>Record</h2>
          <p className="muted small">Rounds this character's side won against rounds it lost.</p>
          <div className={`record record-${side}`}>
            <span>{won} won</span>
            <SplitBar marine={won} xeno={lost} counts={false} label={`${won} won, ${lost} lost`} />
            <span>{lost} lost</span>
          </div>
        </section>
      )}

      {c.awards.length > 0 && (
        <section className="panel">
          <h2>Awards</h2>
          <ul className="awards">
            {c.awards.map((a, i) => (
              <AwardItem key={i} award={a} />
            ))}
          </ul>
        </section>
      )}

      <section>
        <div className="section-head">
          <h2>Rounds</h2>
          {role && (
            <p className="small">
              Showing {rounds.length} of {c.rounds.length}: rounds played as {jobName(role, names.get(role))}.{" "}
              <button type="button" className="link-btn" onClick={() => setFilter(null)}>
                Show all
              </button>
            </p>
          )}
        </div>
        <RoundTable extraHead={c.xeno ? <th>Played as</th> : <th>Role</th>}>
          {rounds.map((r) => (
            <RoundRow key={`${r.server}-${r.roundId}`} round={r} extra={<PlayedAs round={r} xeno={c.xeno} />} />
          ))}
        </RoundTable>
      </section>
    </>
  );
}

/** What the character was in a round. Further bodies in the same round sit behind a "+N" that opens on hover or focus. */
function PlayedAs({ round: r, xeno }: { round: CharacterRound; xeno: boolean }) {
  const label = (e: { name: string; job: string; jobName?: string }) => (xeno ? e.name : jobName(e.job, e.jobName));
  const also = r.also ?? [];
  // The table scrolls sideways on narrow screens, which would clip a popover
  // placed inside it, so it is pinned to the viewport next to the button.
  const [at, setAt] = useState<{ left: number; top: number } | null>(null);
  const open = (el: HTMLElement) => {
    const box = el.getBoundingClientRect();
    setAt({ left: Math.max(8, Math.min(box.left, window.innerWidth - 260)), top: box.bottom + 6 });
  };
  const close = () => setAt(null);
  return (
    <td>
      {label(r)}
      {also.length > 0 && (
        <span className="more-entries" onMouseEnter={(e) => open(e.currentTarget)} onMouseLeave={close}>
          <button
            type="button"
            className="more-btn"
            aria-label={`${also.length} more in this round: ${also.map(label).join(", ")}`}
            onFocus={(e) => open(e.currentTarget)}
            onBlur={close}
            onKeyDown={(e) => e.key === "Escape" && close()}
          >
            +{also.length}
          </button>
          {at && (
            <span className="more-pop" style={at} aria-hidden="true">
              <span className="more-pop-title">Also in this round</span>
              {also.map((e, i) => (
                <span key={i}>{label(e)}</span>
              ))}
            </span>
          )}
        </span>
      )}
    </td>
  );
}
