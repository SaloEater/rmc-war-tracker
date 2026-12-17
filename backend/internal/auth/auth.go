// Package auth signs players in with their Space Station 14 account using
// OpenID Connect. The site never sees a password: the player logs in on the
// SS14 account site, which then tells us only who they are.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// DefaultIssuer is the SS14 account service.
const DefaultIssuer = "https://account.spacestation14.com"

// CallbackPath is where the account site sends the player back to. The full
// URL (public URL + this path) must be registered as a redirect URI.
const CallbackPath = "/api/auth/callback"

// Config identifies this site to the account service.
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	PublicURL    string // the site's own address as players see it, e.g. https://war.example.org
}

// Provider runs the login flow. The account service is contacted on first
// use, not at start-up, so the site still starts while it is unreachable.
type Provider struct {
	cfg Config

	mu       sync.Mutex
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// New returns a Provider, or an error if the configuration is incomplete.
func New(cfg Config) (*Provider, error) {
	if cfg.Issuer == "" {
		cfg.Issuer = DefaultIssuer
	}
	if cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.PublicURL == "" {
		return nil, errors.New("auth: client ID, client secret and public URL are all required")
	}
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	return &Provider{cfg: cfg}, nil
}

func (p *Provider) setup(ctx context.Context) (*oauth2.Config, *oidc.IDTokenVerifier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.oauth != nil {
		return p.oauth, p.verifier, nil
	}
	// Discovery must outlive the request that triggered it.
	ctx = context.WithoutCancel(ctx)
	// The issuer has to match the service's own spelling exactly, and
	// people write it both with and without the final slash.
	bare := strings.TrimRight(p.cfg.Issuer, "/")
	prov, err := oidc.NewProvider(ctx, bare)
	if err != nil {
		var err2 error
		if prov, err2 = oidc.NewProvider(ctx, bare+"/"); err2 != nil {
			return nil, nil, fmt.Errorf("auth: contacting the account service: %w", err)
		}
	}
	p.oauth = &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint:     prov.Endpoint(),
		RedirectURL:  p.cfg.PublicURL + CallbackPath,
		Scopes:       []string{oidc.ScopeOpenID, "profile"},
	}
	p.verifier = prov.Verifier(&oidc.Config{ClientID: p.cfg.ClientID})
	return p.oauth, p.verifier, nil
}

// Attempt is the secret state of one login in progress. It is kept in the
// player's browser between leaving for the account site and coming back.
type Attempt struct {
	State    string // ties the answer to the browser that asked
	Nonce    string // ties the identity token to this attempt
	Verifier string // PKCE: proves the code is redeemed by whoever started
}

// NewAttempt creates fresh random values.
func NewAttempt() Attempt {
	return Attempt{State: RandomToken(), Nonce: RandomToken(), Verifier: oauth2.GenerateVerifier()}
}

// RandomToken returns 32 random bytes as URL-safe text.
func RandomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // the system's random source is broken; nothing is safe
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// AuthURL is where to send the player to log in.
func (p *Provider) AuthURL(ctx context.Context, a Attempt) (string, error) {
	oc, _, err := p.setup(ctx)
	if err != nil {
		return "", err
	}
	return oc.AuthCodeURL(a.State, oidc.Nonce(a.Nonce), oauth2.S256ChallengeOption(a.Verifier)), nil
}

// Identity is what the account service says about the player.
type Identity struct {
	GUID string // account ID; the same value as playerGuid in replays
}

var guidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Exchange redeems the code the account site sent back and returns the
// verified identity.
func (p *Provider) Exchange(ctx context.Context, code string, a Attempt) (Identity, error) {
	oc, verifier, err := p.setup(ctx)
	if err != nil {
		return Identity{}, err
	}
	tok, err := oc.Exchange(ctx, code, oauth2.VerifierOption(a.Verifier))
	if err != nil {
		return Identity{}, fmt.Errorf("auth: redeeming code: %w", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return Identity{}, errors.New("auth: the account service sent no identity token")
	}
	idTok, err := verifier.Verify(ctx, raw)
	if err != nil {
		return Identity{}, fmt.Errorf("auth: identity token rejected: %w", err)
	}
	if idTok.Nonce != a.Nonce {
		return Identity{}, errors.New("auth: identity token belongs to another login attempt")
	}
	guid := strings.ToLower(idTok.Subject)
	if !guidRe.MatchString(guid) {
		return Identity{}, errors.New("auth: account ID is not a GUID")
	}
	return Identity{GUID: guid}, nil
}
