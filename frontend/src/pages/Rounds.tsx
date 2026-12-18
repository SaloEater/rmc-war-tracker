import { useSearchParams } from "react-router-dom";
import { api } from "../api";
import { useApi } from "../useApi";
import { OUTCOME_KEYS, outcomeLabel } from "../format";
import { Pending } from "../components/Notice";
import { RoundRow, RoundTable } from "../components/RoundRow";

const PAGE = 25;
const WINNERS = [
  { value: "", label: "Any side" },
  { value: "marine", label: "Marines" },
  { value: "xeno", label: "Xenos" },
  { value: "draw", label: "Draw" },
  { value: "unknown", label: "No winner" },
];

export function Rounds() {
  const [params, setParams] = useSearchParams();
  const planet = params.get("planet") ?? "";
  const winner = params.get("winner") ?? "";
  const outcome = params.get("outcome") ?? "";
  const page = Math.max(1, Number(params.get("page")) || 1);

  const planets = useApi((s) => api.planets("total", s), []);
  const list = useApi(
    (s) => api.rounds({ planet, winner, outcome, limit: PAGE, offset: (page - 1) * PAGE }, s),
    [planet, winner, outcome, page],
  );

  // Changing a filter goes back to the first page; the URL holds all state so
  // filtered views can be linked and the back button works.
  const set = (key: string, value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    if (key !== "page") next.delete("page");
    setParams(next, { replace: key !== "page" });
  };

  const filtered = planet || winner || outcome;
  const pages = list.data ? Math.max(1, Math.ceil(list.data.total / PAGE)) : 1;

  return (
    <>
      <div className="page-head">
        <h1>Rounds</h1>
        {list.data && (
          <p className="muted">
            {list.data.total} {list.data.total === 1 ? "round" : "rounds"}
            {filtered ? " match" : " on record"}
          </p>
        )}
      </div>

      <form className="filters" onSubmit={(e) => e.preventDefault()}>
        <label>
          <span>Planet</span>
          <select value={planet} onChange={(e) => set("planet", e.target.value)}>
            <option value="">All planets</option>
            {planets.data?.map((p) => (
              <option key={p.planet} value={p.planet}>
                {p.planet}
              </option>
            ))}
            {planet && !planets.data?.some((p) => p.planet === planet) && <option value={planet}>{planet}</option>}
          </select>
        </label>
        <fieldset className="segmented">
          <legend>Winner</legend>
          {WINNERS.map((w) => (
            <label key={w.value} className={`seg seg-${w.value || "any"}`}>
              <input type="radio" name="winner" checked={winner === w.value} onChange={() => set("winner", w.value)} />
              <span>{w.label}</span>
            </label>
          ))}
        </fieldset>
        <label>
          <span>Result</span>
          <select value={outcome} onChange={(e) => set("outcome", e.target.value)}>
            <option value="">Any result</option>
            {OUTCOME_KEYS.map((o) => (
              <option key={o} value={o}>
                {outcomeLabel(o)}
              </option>
            ))}
          </select>
        </label>
        {filtered && (
          <button type="button" className="btn-ghost" onClick={() => setParams({}, { replace: true })}>
            Clear filters
          </button>
        )}
      </form>

      {!list.data ? (
        <Pending state={list} what="list" />
      ) : list.data.rounds.length === 0 ? (
        <p className="empty">No rounds match these filters.</p>
      ) : (
        <div className={list.status === "loading" ? "stale" : undefined}>
          <RoundTable>
            {list.data.rounds.map((r) => (
              <RoundRow key={`${r.server}-${r.roundId}`} round={r} />
            ))}
          </RoundTable>
          {pages > 1 && (
            <nav className="pager" aria-label="Pages">
              <button type="button" disabled={page <= 1} onClick={() => set("page", String(page - 1))}>
                Newer
              </button>
              <span>
                Page {page} of {pages}
              </span>
              <button type="button" disabled={page >= pages} onClick={() => set("page", String(page + 1))}>
                Older
              </button>
            </nav>
          )}
        </div>
      )}
    </>
  );
}
