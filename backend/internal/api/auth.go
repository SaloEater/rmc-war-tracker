package api

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"wartracker/internal/auth"
	"wartracker/internal/store"
)

const (
	sessionCookie = "wt_session"
	attemptCookie = "wt_login"
	sessionTTL    = 30 * 24 * time.Hour
	attemptTTL    = 10 * time.Minute
)

func (s *Server) authRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/login", s.login)
	mux.HandleFunc("GET "+auth.CallbackPath, s.callback)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("POST /api/auth/dev-login", s.devLogin)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("PUT /api/me/hidden", s.setHidden)
}

// secure reports whether cookies are HTTPS-only. Local development runs
// over plain HTTP, where such cookies would never be sent back.
func (s *Server) secure() bool { return strings.HasPrefix(s.PublicURL, "https://") }

func (s *Server) setCookie(w http.ResponseWriter, name, value, path string, ttl time.Duration) {
	c := &http.Cookie{
		Name: name, Value: value, Path: path,
		HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode,
		MaxAge: int(ttl.Seconds()),
	}
	if ttl <= 0 {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// profilePage is where the browser lands after a login attempt.
func (s *Server) profilePage(query string) string {
	return strings.TrimRight(s.PublicURL, "/") + "/profile" + query
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		s.write(w, http.StatusServiceUnavailable, map[string]string{"error": "login is not configured on this site"})
		return
	}
	a := auth.NewAttempt()
	to, err := s.Auth.AuthURL(r.Context(), a)
	if err != nil {
		s.Log.Error("login unavailable", "err", err)
		http.Redirect(w, r, s.profilePage("?login=unavailable"), http.StatusSeeOther)
		return
	}
	s.setCookie(w, attemptCookie, a.State+"."+a.Nonce+"."+a.Verifier, "/api/auth", attemptTTL)
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		s.write(w, http.StatusServiceUnavailable, map[string]string{"error": "login is not configured on this site"})
		return
	}
	fail := func(why string, err error) {
		s.Log.Warn("login failed", "why", why, "err", err)
		s.setCookie(w, attemptCookie, "", "/api/auth", 0)
		http.Redirect(w, r, s.profilePage("?login=failed"), http.StatusSeeOther)
	}
	c, err := r.Cookie(attemptCookie)
	if err != nil {
		fail("no login in progress in this browser", err)
		return
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 3 {
		fail("malformed attempt cookie", nil)
		return
	}
	a := auth.Attempt{State: parts[0], Nonce: parts[1], Verifier: parts[2]}
	q := r.URL.Query()
	if q.Get("state") != a.State {
		fail("state mismatch", nil)
		return
	}
	if e := q.Get("error"); e != "" {
		fail("account service refused", errors.New(e))
		return
	}
	id, err := s.Auth.Exchange(r.Context(), q.Get("code"), a)
	if err != nil {
		fail("exchange", err)
		return
	}
	if err := s.startSession(w, r, id.GUID); err != nil {
		fail("creating session", err)
		return
	}
	s.setCookie(w, attemptCookie, "", "/api/auth", 0)
	http.Redirect(w, r, s.profilePage(""), http.StatusSeeOther)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, guid string) error {
	token := auth.RandomToken()
	if err := s.Store.CreateSession(r.Context(), token, guid, sessionTTL); err != nil {
		return err
	}
	s.setCookie(w, sessionCookie, token, "/", sessionTTL)
	return nil
}

// account returns the logged-in account's GUID, or "" for a visitor.
func (s *Server) account(r *http.Request) (string, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return "", nil
	}
	guid, err := s.Store.SessionAccount(r.Context(), c.Value)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	return guid, err
}

// sameSite rejects state-changing requests that another website made the
// browser send. The session cookie is SameSite=Lax, which already keeps it
// off such requests; this is a second, independent check.
func (s *Server) sameSite(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // not a browser cross-origin request
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Host == r.Host {
		return true
	}
	pub, err := url.Parse(s.PublicURL)
	return err == nil && s.PublicURL != "" && u.Scheme == pub.Scheme && u.Host == pub.Host
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if !s.sameSite(r) {
		s.write(w, http.StatusForbidden, map[string]string{"error": "cross-site request"})
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if err := s.Store.DeleteSession(r.Context(), c.Value); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.setCookie(w, sessionCookie, "", "/", 0)
	w.WriteHeader(http.StatusNoContent)
}

// devLogin signs in as any known player by username, with no password. It
// exists so the profile page can be tried before the site is registered with
// the account service, and is off unless explicitly enabled.
func (s *Server) devLogin(w http.ResponseWriter, r *http.Request) {
	if !s.DevLogin {
		s.write(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	var body struct {
		Username string `json:"username"`
	}
	if !s.sameSite(r) || !readJSON(r, &body) || body.Username == "" {
		s.badRequest(w, "send JSON with a username")
		return
	}
	guid, err := s.Store.AccountByUsername(r.Context(), body.Username)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.startSession(w, r, guid); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// meResponse is the visitor's own state. It is the only place the API ever
// returns an account username, and only to that account's owner.
type meResponse struct {
	LoginEnabled bool `json:"loginEnabled"`
	DevLogin     bool `json:"devLogin,omitempty"`
	LoggedIn     bool `json:"loggedIn"`
	*store.Profile
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	resp := meResponse{LoginEnabled: s.Auth != nil, DevLogin: s.DevLogin}
	guid, err := s.account(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if guid != "" {
		p, err := s.Store.GetProfile(r.Context(), guid)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		resp.LoggedIn, resp.Profile = true, p
	}
	s.write(w, http.StatusOK, resp)
}

func (s *Server) setHidden(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.sameSite(r) {
		s.write(w, http.StatusForbidden, map[string]string{"error": "cross-site request"})
		return
	}
	guid, err := s.account(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if guid == "" {
		s.write(w, http.StatusUnauthorized, map[string]string{"error": "log in first"})
		return
	}
	var body struct {
		Hidden *bool `json:"hidden"`
	}
	if !readJSON(r, &body) || body.Hidden == nil {
		s.badRequest(w, `send JSON like {"hidden": true}`)
		return
	}
	if err := s.Store.SetHidden(r.Context(), guid, *body.Hidden); err != nil {
		s.fail(w, r, err)
		return
	}
	s.write(w, http.StatusOK, map[string]bool{"hidden": *body.Hidden})
}

// readJSON decodes a small JSON body. Requiring the JSON content type also
// keeps plain HTML forms on other sites from producing a valid request.
func readJSON(r *http.Request, into any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return false
	}
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<10)).Decode(into) == nil
}
