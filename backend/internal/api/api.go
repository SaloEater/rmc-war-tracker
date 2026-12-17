// Package api serves the read-only JSON API consumed by the website.
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"wartracker/internal/store"
)

// Server holds the API's dependencies.
type Server struct {
	Store *store.Store
	Log   *slog.Logger
	// AllowOrigin, when set, is sent as Access-Control-Allow-Origin so a
	// frontend on another origin (e.g. the dev server) can call the API.
	AllowOrigin string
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
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.AllowOrigin != "" {
			w.Header().Set("Access-Control-Allow-Origin", s.AllowOrigin)
		}
		mux.ServeHTTP(w, r)
	})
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
