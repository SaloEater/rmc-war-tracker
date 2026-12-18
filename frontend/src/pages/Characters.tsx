import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { useApi } from "../useApi";
import { Pending } from "../components/Notice";

export function Characters() {
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const [text, setText] = useState(q);

  // Search as the user types, after a short pause.
  useEffect(() => {
    const id = setTimeout(() => {
      const trimmed = text.trim();
      if (trimmed !== q) setParams(trimmed ? { q: trimmed } : {}, { replace: true });
    }, 250);
    return () => clearTimeout(id);
  }, [text, q, setParams]);

  const ready = q.length >= 2;
  const hits = useApi((s) => (ready ? api.searchCharacters(q, s) : Promise.resolve([])), [q, ready]);

  return (
    <>
      <div className="page-head">
        <h1>Characters</h1>
        <p className="muted">Look up a marine by the start of their name, or a xeno by its tag (the letters in brackets, such as SE).</p>
      </div>
      <form className="search" role="search" onSubmit={(e) => e.preventDefault()}>
        <label htmlFor="char-q" className="sr-only">
          Character name
        </label>
        <input
          id="char-q"
          type="search"
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="Character name"
          autoComplete="off"
          autoFocus
        />
      </form>
      {!ready ? (
        <p className="empty">Type at least two letters.</p>
      ) : !hits.data ? (
        <Pending state={hits} what="search" />
      ) : hits.data.length === 0 ? (
        <p className="empty">No character's name starts with “{q}”.</p>
      ) : (
        <ul className="hits">
          {hits.data.map((h) => (
            <li key={h.id}>
              <Link to={`/characters/${h.id}`}>
                <span>{h.name}</span>
                <span className="muted">
                  {h.rounds} {h.rounds === 1 ? "round" : "rounds"}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
