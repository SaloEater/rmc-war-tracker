import { useState, type FormEvent } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { useMe } from "../me";
import { Notice } from "../components/Notice";
import { ago } from "../format";

export function Profile() {
  const { me, error, reload } = useMe();
  const [params] = useSearchParams();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");

  if (!me) {
    return error ? (
      <Notice title="Could not load your profile" text={`The server did not answer (${error.message}). Try again in a moment.`} />
    ) : (
      <div className="loading" role="status" aria-label="Loading" />
    );
  }

  /** Runs a change, then re-reads the profile so the page shows what the server stored. */
  const run = async (action: () => Promise<void>, failure: string) => {
    setBusy(true);
    setProblem("");
    try {
      await action();
    } catch (e) {
      setProblem(`${failure} (${(e as Error).message}).`);
    }
    await reload();
    setBusy(false);
  };

  if (!me.loggedIn) {
    const outcome = params.get("login");
    return (
      <>
        <div className="page-head">
          <h1>Log in</h1>
          <p className="muted">Log in with your Space Station 14 account to manage how your characters appear here.</p>
        </div>
        {outcome === "failed" && (
          <p className="alert" role="alert">
            The login did not complete. Nothing was changed. Try again.
          </p>
        )}
        {outcome === "unavailable" && (
          <p className="alert" role="alert">
            The SS14 account service cannot be reached right now. Try again later.
          </p>
        )}
        <div className="panel profile-panel">
          {me.loginEnabled ? (
            <>
              <p>
                You enter your password on the official SS14 account site, not here. This site only learns which account
                you are, so it can find your characters.
              </p>
              <a className="btn btn-primary" href="/api/auth/login">
                Log in with SS14 account
              </a>
            </>
          ) : (
            <p className="muted">Login is not set up on this site yet.</p>
          )}
          {me.devLogin && <DevLogin busy={busy} onLogin={(name) => run(() => api.devLogin(name), "No player with that username")} />}
          {problem && (
            <p className="alert" role="alert">
              {problem}
            </p>
          )}
        </div>
      </>
    );
  }

  const hidden = me.hidden ?? false;
  const characters = me.characters ?? [];
  return (
    <>
      <div className="page-head">
        <h1>{me.username || "Your profile"}</h1>
        <p className="muted">Only you can see this page.</p>
      </div>

      <section className="panel profile-panel" aria-labelledby="hide-title">
        <div className="switch-row">
          <div>
            <h2 id="hide-title">Hide my characters</h2>
            <p className="muted">
              {hidden
                ? "Your characters are hidden. Visitors see “[hidden]” in rosters, awards and the memorial, and your character pages and search results are gone."
                : "Your characters are public: they appear in rosters, awards, the memorial and search, like everyone else's."}
            </p>
          </div>
          <button
            type="button"
            role="switch"
            aria-checked={hidden}
            aria-labelledby="hide-title"
            className="switch"
            disabled={busy}
            onClick={() => run(() => api.setHidden(!hidden), "The change was not saved")}
          >
            <span className="switch-knob" />
          </button>
        </div>
        <p className="muted small">
          Rounds still count toward planet results and head counts either way; only your names are removed. It applies to
          past and future rounds, and you can switch it back at any time.
        </p>
        {problem && (
          <p className="alert" role="alert">
            {problem}
          </p>
        )}
      </section>

      <div className="section-head">
        <h2>Your characters</h2>
      </div>
      {characters.length === 0 ? (
        <p className="empty">None of your characters are in the recorded rounds yet.</p>
      ) : (
        <ul className="hits">
          {characters.map((c) => {
            const row = (
              <>
                <span>{c.name}</span>
                <span className="muted">
                  {c.rounds} {c.rounds === 1 ? "round" : "rounds"}
                  {c.lastPlayedAt && `, last ${ago(c.lastPlayedAt)}`}
                </span>
              </>
            );
            // A hidden character has no public page to link to.
            return <li key={c.id}>{hidden ? <div className="hit-static">{row}</div> : <Link to={`/characters/${c.id}`}>{row}</Link>}</li>;
          })}
        </ul>
      )}

      <p className="profile-actions">
        <button type="button" className="btn" disabled={busy} onClick={() => run(api.logout, "Could not log out")}>
          Log out
        </button>
      </p>
    </>
  );
}

/** Password-less login for local testing; the server only offers it when started with -dev-login. */
function DevLogin({ busy, onLogin }: { busy: boolean; onLogin: (username: string) => void }) {
  const [name, setName] = useState("");
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (name.trim()) onLogin(name.trim());
  };
  return (
    <form className="dev-login" onSubmit={submit}>
      <p className="muted small">Development login is on: log in as any player without a password. Local testing only.</p>
      <label htmlFor="dev-user" className="sr-only">
        In-game username
      </label>
      <input id="dev-user" value={name} onChange={(e) => setName(e.target.value)} placeholder="In-game username" autoComplete="off" />
      <button type="submit" className="btn" disabled={busy || !name.trim()}>
        Log in as this player
      </button>
    </form>
  );
}
