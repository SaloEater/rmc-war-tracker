// Package api serves the read-only JSON API consumed by the website.
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"wartracker/internal/auth"
	"wartracker/internal/store"
)

// Server holds the API's dependencies.
type Server struct {
	Store *store.Store
	Log   *slog.Logger
	// AllowOrigin, when set, is sent as Access-Control-Allow-Origin so a
	// frontend on another origin (e.g. the dev server) can call the API.
	AllowOrigin string
	// StaticDir, when set, is the built website (frontend/dist). Files in it
	// are served as-is and every other non-API path gets index.html, so the
	// site's client-side routes work on reload.
	StaticDir string
	// Auth, when set, enables login with an SS14 account.
	Auth *auth.Provider
	// PublicURL is the site's address as players see it. Login redirects
	// return there, and cookies are HTTPS-only unless it starts with http://.
	PublicURL string
	// DevLogin enables password-less login as any player. Never in production.
	DevLogin bool
}

// Handler returns the HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/planets", s.planets)
	mux.HandleFunc("GET /api/rounds", s.rounds)
	mux.HandleFunc("GET /api/rounds/{server}/{roundId}", s.round)
	mux.HandleFunc("GET /api/stats/daily", s.daily)
	mux.HandleFunc("GET /api/characters", s.characters)
	mux.HandleFunc("GET /api/characters/{id}", s.character)
	s.authRoutes(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		s.write(w, http.StatusNotFound, map[string]string{"error": "not found"})
	})
	if s.StaticDir != "" {
		mux.HandleFunc("/", s.static)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.AllowOrigin != "" {
			w.Header().Set("Access-Control-Allow-Origin", s.AllowOrigin)
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// filepath.Join cleans the path, and the leading "/" keeps ".." from
	// climbing out of StaticDir.
	name := filepath.Join(s.StaticDir, filepath.FromSlash(filepath.Clean("/"+r.URL.Path)))
	if info, err := os.Stat(name); err == nil && !info.IsDir() {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			// Vite puts a content hash in these file names.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFile(w, r, name)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(s.StaticDir, "index.html"))
}

func (s *Server) write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		s.Log.Warn("writing response", "err", err)
	}
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		s.write(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	s.Log.Error("request failed", "path", r.URL.Path, "err", err)
	s.write(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
}

func (s *Server) badRequest(w http.ResponseWriter, msg string) {
	s.write(w, http.StatusBadRequest, map[string]string{"error": msg})
}

// intParam reads an optional non-negative integer query parameter.
func intParam(r *http.Request, name string) (int, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= 0
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.Totals(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.write(w, http.StatusOK, t)
}

func (s *Server) planets(w http.ResponseWriter, r *http.Request) {
	p, err := s.Store.Planets(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.write(w, http.StatusOK, map[string]any{"planets": p})
}

func (s *Server) rounds(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, ok1 := intParam(r, "limit")
	offset, ok2 := intParam(r, "offset")
	if !ok1 || !ok2 {
		s.badRequest(w, "limit and offset must be non-negative integers")
		return
	}
	rounds, total, err := s.Store.ListRounds(r.Context(), store.RoundFilter{
		Planet: q.Get("planet"), Winner: q.Get("winner"), Outcome: q.Get("outcome"), Server: q.Get("server"),
		Limit: limit, Offset: offset,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.write(w, http.StatusOK, map[string]any{"total": total, "rounds": rounds})
}

func (s *Server) round(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("roundId"))
	if err != nil {
		s.badRequest(w, "round id must be a number")
		return
	}
	d, err := s.Store.GetRound(r.Context(), r.PathValue("server"), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.write(w, http.StatusOK, d)
}

func (s *Server) daily(w http.ResponseWriter, r *http.Request) {
	days, ok := intParam(r, "days")
	if !ok {
		s.badRequest(w, "days must be a non-negative integer")
		return
	}
	d, err := s.Store.Daily(r.Context(), days)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.write(w, http.StatusOK, map[string]any{"days": d})
}

func (s *Server) characters(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if len([]rune(q)) < 2 {
		s.badRequest(w, "q must be at least 2 characters")
		return
	}
	hits, err := s.Store.SearchCharacters(r.Context(), q, 20)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.write(w, http.StatusOK, map[string]any{"characters": hits})
}

func (s *Server) character(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.badRequest(w, "character id must be a number")
		return
	}
	d, err := s.Store.GetCharacter(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.write(w, http.StatusOK, d)
}
