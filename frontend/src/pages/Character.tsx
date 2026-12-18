import { Link, useParams } from "react-router-dom";
import { api } from "../api";
import { useApi } from "../useApi";
import { jobName } from "../format";
import { Pending } from "../components/Notice";
import { RoundRow, RoundTable } from "../components/RoundRow";
import { SplitBar } from "../components/SplitBar";
import { AwardItem } from "./Round";

export function Character() {
  const { id = "" } = useParams();
  const state = useApi((s) => api.character(id, s), [id]);
  const c = state.data;
  if (!c) return <Pending state={state} what="character" />;

  const won = c.rounds.filter((r) => r.won === true).length;
  const lost = c.rounds.filter((r) => r.won === false).length;
  const jobs = new Map<string, number>();
  const names = new Map<string, string | undefined>();
  for (const r of c.rounds) {
    jobs.set(r.job, (jobs.get(r.job) ?? 0) + 1);
    names.set(r.job, r.jobName);
  }
  const topJobs = [...jobs.entries()].sort((a, b) => b[1] - a[1]);
  const side = c.rounds[0]?.side ?? "unknown";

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
                <li key={job} className="chip">
                  {jobName(job, names.get(job))} <b>{n}</b>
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
        </div>
        <RoundTable extraHead={c.xeno ? <th>Played as</th> : <th>Role</th>}>
          {c.rounds.map((r) => (
            <RoundRow key={`${r.server}-${r.roundId}`} round={r} extra={<td>{c.xeno ? r.name : jobName(r.job, r.jobName)}</td>} />
          ))}
        </RoundTable>
      </section>
    </>
  );
}
