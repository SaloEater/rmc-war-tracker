import { NavLink, Route, Routes, useLocation } from "react-router-dom";
import { AnimatePresence, MotionConfig, motion } from "motion/react";
import { THEMES, useTheme } from "./theme";
import { Home } from "./pages/Home";
import { Rounds } from "./pages/Rounds";
import { Round } from "./pages/Round";
import { Characters } from "./pages/Characters";
import { Character } from "./pages/Character";
import { Profile } from "./pages/Profile";
import { Notice } from "./components/Notice";
import { MeProvider, useMe } from "./me";

export function App() {
  return (
    <MeProvider>
      <Shell />
    </MeProvider>
  );
}

function Shell() {
  const [theme, setTheme] = useTheme();
  const { me } = useMe();
  const canLogIn = me && (me.loggedIn || me.loginEnabled || me.devLogin);
  const location = useLocation();
  return (
    <MotionConfig reducedMotion="user">
      <div className="shell">
        <header className="topbar">
          <NavLink to="/" className="brand" aria-label="War Tracker home">
            <span className="brand-mark" aria-hidden="true" />
            <span className="brand-text">
              War Tracker <small>RMC-14</small>
            </span>
          </NavLink>
          <nav className="nav" aria-label="Main">
            <NavLink to="/" end>
              Current war
            </NavLink>
            <NavLink to="/all-time">All time</NavLink>
            <NavLink to="/rounds">Rounds</NavLink>
            <NavLink to="/characters">Characters</NavLink>
            {canLogIn && <NavLink to="/profile">{me.loggedIn ? "Profile" : "Log in"}</NavLink>}
          </nav>
          <div className="theme-switch" role="group" aria-label="Theme">
            {THEMES.map((t) => (
              <button
                key={t.id}
                type="button"
                className={`theme-btn theme-btn-${t.id}`}
                aria-pressed={theme === t.id}
                onClick={() => setTheme(t.id)}
              >
                {theme === t.id && (
                  <motion.span layoutId="theme-pill" className="theme-pill" transition={{ type: "spring", stiffness: 500, damping: 38 }} />
                )}
                <span className="theme-btn-label">{t.label}</span>
              </button>
            ))}
          </div>
        </header>

        <AnimatePresence mode="wait" initial={false}>
          <motion.main
            key={location.pathname}
            className="page"
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.18 }}
          >
            <Routes location={location}>
              <Route path="/" element={<Home scope="current" />} />
              <Route path="/all-time" element={<Home scope="total" />} />
              <Route path="/rounds" element={<Rounds />} />
              <Route path="/rounds/:server/:roundId" element={<Round />} />
              <Route path="/characters" element={<Characters />} />
              <Route path="/characters/:id" element={<Character />} />
              <Route path="/profile" element={<Profile />} />
              <Route path="*" element={<Notice title="Page not found" text="There is nothing at this address." />} />
            </Routes>
          </motion.main>
        </AnimatePresence>

        <footer className="footer">
          Unofficial fan project, not affiliated with the RMC-14 team. Built from the public round replays.
        </footer>
      </div>
    </MotionConfig>
  );
}
