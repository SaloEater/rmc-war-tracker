package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"wartracker/internal/api"
	"wartracker/internal/auth"
	"wartracker/internal/store"
)

// fakeAccountService is a minimal OpenID Connect provider standing in for
// account.spacestation14.com. It logs everyone in as `subject`.
type fakeAccountService struct {
	*httptest.Server
	subject  string
	clientID string
	codes    map[string]codeInfo
}

type codeInfo struct{ nonce, challenge string }

func newFakeAccountService(t *testing.T, clientID, subject string) *fakeAccountService {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeAccountService{subject: subject, clientID: clientID, codes: map[string]codeInfo{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.URL, "authorization_endpoint": f.URL + "/authorize", "token_endpoint": f.URL + "/token",
			"jwks_uri": f.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		code := auth.RandomToken()
		f.codes[code] = codeInfo{nonce: q.Get("nonce"), challenge: q.Get("code_challenge")}
		to := q.Get("redirect_uri") + "?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
		http.Redirect(w, r, to, http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		info, ok := f.codes[r.Form.Get("code")]
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != info.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		delete(f.codes, r.Form.Get("code"))
		now := time.Now()
		idToken, err := jwt.Signed(signer).Claims(map[string]any{
			"iss": f.URL, "sub": f.subject, "aud": f.clientID, "nonce": info.nonce,
			"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		}).Serialize()
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "x", "token_type": "Bearer", "id_token": idToken})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func send(t *testing.T, c *http.Client, method, url, contentType, body string, wantStatus int, into any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d, want %d: %s", method, url, resp.StatusCode, wantStatus, data)
	}
	if into != nil {
		if err := json.Unmarshal(data, into); err != nil {
			t.Fatalf("%s %s: %v: %s", method, url, err, data)
		}
	}
}

type meBody struct {
	LoginEnabled bool
	LoggedIn     bool
	Username     string
	Hidden       bool
	Characters   []store.OwnCharacter
}

func TestLoginAndHideSwitch(t *testing.T) {
	st, anon, _ := setup(t)
	ctx := context.Background()
	rawID := seed(t, st)

	// The fixture's squad leader, who also receives the round's medal.
	const guid = "11111111-1111-1111-1111-111111111111"
	fake := newFakeAccountService(t, "war-tracker", strings.ToUpper(guid)) // the GUID's case must not matter

	// The site under test, at its own address so redirects can come back.
	var site *httptest.Server
	srv := &api.Server{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/profile" { // the React page; anything will do here
			w.Write([]byte("profile page"))
			return
		}
		srv.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(site.Close)
	srv.PublicURL = site.URL
	var err error
	if srv.Auth, err = auth.New(auth.Config{Issuer: fake.URL + "/", ClientID: "war-tracker", ClientSecret: "s3cret", PublicURL: site.URL}); err != nil {
		t.Fatal(err)
	}

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}

	var me meBody
	send(t, browser, "GET", site.URL+"/api/me", "", "", 200, &me)
	if !me.LoginEnabled || me.LoggedIn {
		t.Fatalf("before login: %+v", me)
	}
	send(t, browser, "PUT", site.URL+"/api/me/hidden", "application/json", `{"hidden":true}`, 401, nil)

	// A callback nobody asked for, or with the wrong state, logs nobody in.
	send(t, browser, "GET", site.URL+"/api/auth/callback?code=x&state=y", "", "", 200, nil)
	send(t, browser, "GET", site.URL+"/api/me", "", "", 200, &me)
	if me.LoggedIn {
		t.Fatal("forged callback logged someone in")
	}

	// The whole round trip: site -> account service -> site -> profile page.
	send(t, browser, "GET", site.URL+"/api/auth/login", "", "", 200, nil)
	me = meBody{}
	send(t, browser, "GET", site.URL+"/api/me", "", "", 200, &me)
	if !me.LoggedIn || me.Hidden || len(me.Characters) != 1 || me.Username == "" {
		t.Fatalf("after login: %+v", me)
	}
	own := me.Characters[0]

	// Public before hiding.
	var detail store.RoundDetail
	get(t, anon.URL+"/api/rounds/alamo/4242", 200, &detail)
	raw, _ := json.Marshal(detail)
	if !bytes.Contains(raw, []byte(own.Name)) {
		t.Fatalf("fixture changed? %q is not in the round", own.Name)
	}

	// Requests another website tricks the browser into sending are refused.
	req, _ := http.NewRequest("PUT", site.URL+"/api/me/hidden", strings.NewReader(`{"hidden":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	if resp, err := browser.Do(req); err != nil || resp.StatusCode != 403 {
		t.Fatalf("cross-site request: %v %v", resp, err)
	}
	send(t, browser, "PUT", site.URL+"/api/me/hidden", "text/plain", `{"hidden":true}`, 400, nil)

	send(t, browser, "PUT", site.URL+"/api/me/hidden", "application/json", `{"hidden":true}`, 200, nil)

	// Hidden everywhere the public can look: roster, awards, memorial,
	// search and the character page.
	detail = store.RoundDetail{}
	get(t, anon.URL+"/api/rounds/alamo/4242", 200, &detail)
	raw, _ = json.Marshal(detail)
	if bytes.Contains(raw, []byte(own.Name)) {
		t.Errorf("hidden name still in the round: %s", raw)
	}
	if !bytes.Contains(raw, []byte(store.HiddenName)) {
		t.Error("expected masked entries in the round")
	}
	get(t, anon.URL+"/api/characters/"+itoa(own.ID), 404, nil)
	var hits struct{ Characters []store.CharacterHit }
	get(t, anon.URL+"/api/characters?q="+url.QueryEscape(own.Name[:3]), 200, &hits)
	for _, h := range hits.Characters {
		if h.ID == own.ID {
			t.Error("hidden character found by search")
		}
	}
	// The owner still sees their own data, and re-processing keeps the choice.
	if err := st.Process(ctx, rawID); err != nil {
		t.Fatal(err)
	}
	me = meBody{}
	send(t, browser, "GET", site.URL+"/api/me", "", "", 200, &me)
	if !me.Hidden || len(me.Characters) != 1 {
		t.Errorf("owner view while hidden: %+v", me)
	}

	// Switching back and logging out.
	send(t, browser, "PUT", site.URL+"/api/me/hidden", "application/json", `{"hidden":false}`, 200, nil)
	get(t, anon.URL+"/api/characters/"+itoa(own.ID), 200, nil)
	send(t, browser, "POST", site.URL+"/api/auth/logout", "", "", 204, nil)
	me = meBody{}
	send(t, browser, "GET", site.URL+"/api/me", "", "", 200, &me)
	if me.LoggedIn {
		t.Error("still logged in after logout")
	}

	// The development login is off unless asked for.
	send(t, browser, "POST", site.URL+"/api/auth/dev-login", "application/json", `{"username":"x"}`, 404, nil)
}

func TestLoginDisabled(t *testing.T) {
	_, srv, _ := setup(t)
	var me meBody
	get(t, srv.URL+"/api/me", 200, &me)
	if me.LoginEnabled || me.LoggedIn {
		t.Errorf("me = %+v", me)
	}
	get(t, srv.URL+"/api/auth/login", 503, nil)
}
