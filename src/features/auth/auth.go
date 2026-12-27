// Package auth owns login sessions, the OpenID Connect flow and the scoped API
// tokens MCP clients authenticate with. With auth.enabled false there is no
// login and tokens belong to the built-in local user; tokens are required
// either way. The library is shared: every user who can log in has full access
// to it, and only API tokens are per user.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/contre95/soulsolid/src/features/config"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// LocalUserID is the ID of the built-in user when auth is disabled.
const LocalUserID = "local"

var (
	// ErrNoSession is returned for unknown or expired session tokens.
	ErrNoSession = errors.New("no session")
	// ErrInvalidAPIToken is returned for unknown or expired API tokens.
	ErrInvalidAPIToken = errors.New("invalid api token")
)

// User is someone who can log in.
type User struct {
	ID      string
	Issuer  string // OIDC issuer URL, or "local"
	Subject string // OIDC subject claim, unique per issuer
	Email   string
	Name    string
	Created int64 // POSIX seconds
}

// DisplayName is the best label available for the user.
func (u *User) DisplayName() string {
	switch {
	case u.Name != "":
		return u.Name
	case u.Email != "":
		return u.Email
	default:
		return u.Subject
	}
}

// Store persists users, sessions and API tokens.
type Store interface {
	// UpsertUser returns the user with u's (issuer, subject) identity, creating
	// it if missing and refreshing name and email otherwise.
	UpsertUser(ctx context.Context, u *User) (*User, error)
	AddSession(ctx context.Context, tokenHash, userID string, expires int64) error
	// UserBySession returns ErrNoSession for unknown or expired sessions.
	UserBySession(ctx context.Context, tokenHash string, now int64) (*User, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteExpiredSessions(ctx context.Context, now int64) error
	AddAPIToken(ctx context.Context, t *APIToken) error
	// UseAPIToken resolves an unexpired token and stamps its last use;
	// ErrInvalidAPIToken otherwise.
	UseAPIToken(ctx context.Context, tokenHash string, now int64) (*APIToken, error)
	// UpdateAPIToken changes scopes and expiry, only for a token of t.UserID.
	UpdateAPIToken(ctx context.Context, t *APIToken) error
	// DeleteAPIToken deletes the token only if it belongs to userID.
	DeleteAPIToken(ctx context.Context, id, userID string) error
	ListAPITokens(ctx context.Context, userID string) ([]*APIToken, error)
}

// Service drives authentication.
type Service struct {
	store      Store
	cfg        *config.Manager
	publicURLs []string // without trailing slash; [0] is the fallback
	endpoint   oauth2.Endpoint
	verifiers  map[string]*oidc.IDTokenVerifier // by public URL
}

// NewService builds the auth service. With auth enabled it runs OIDC discovery,
// so the provider must be reachable at startup.
func NewService(ctx context.Context, store Store, cfg *config.Manager) (*Service, error) {
	s := &Service{store: store, cfg: cfg}
	a := cfg.Get().Auth
	if !a.Enabled {
		if _, err := store.UpsertUser(ctx, &User{ID: LocalUserID, Issuer: "local", Subject: "local", Created: time.Now().Unix()}); err != nil {
			return nil, fmt.Errorf("ensuring local user: %w", err)
		}
		return s, nil
	}
	provider, err := oidc.NewProvider(ctx, a.OIDC.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery for %q: %w", a.OIDC.Issuer, err)
	}
	s.endpoint = provider.Endpoint()
	if a.OIDC.CIMD {
		// CIMD clients are public: there is no secret to put in a header.
		s.endpoint.AuthStyle = oauth2.AuthStyleInParams
	}
	s.verifiers = map[string]*oidc.IDTokenVerifier{}
	for _, u := range a.PublicURLs {
		publicURL := strings.TrimRight(u, "/")
		s.publicURLs = append(s.publicURLs, publicURL)
		// Under CIMD each public URL is its own client, so has its own audience.
		clientID := a.OIDC.ClientID
		if a.OIDC.CIMD {
			clientID = clientMetadataURL(publicURL)
		}
		s.verifiers[publicURL] = provider.Verifier(&oidc.Config{ClientID: clientID})
	}
	return s, nil
}

// Enabled reports whether login is required.
func (s *Service) Enabled() bool { return s.cfg.Get().Auth.Enabled }

func (s *Service) oauthConfig(publicURL string) *oauth2.Config {
	a := s.cfg.Get().Auth
	clientID, clientSecret := a.OIDC.ClientID, a.OIDC.ClientSecret
	if a.OIDC.CIMD {
		clientID, clientSecret = clientMetadataURL(publicURL), ""
	}
	return &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Endpoint:     s.endpoint,
		RedirectURL:  publicURL + "/auth/callback",
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
}

// publicURL returns the configured public URL matching the request's Host
// header (port included), or the first one.
func (s *Service) publicURL(host string) string {
	for _, u := range s.publicURLs {
		if parsed, err := url.Parse(u); err == nil && strings.EqualFold(parsed.Host, host) {
			return u
		}
	}
	if len(s.publicURLs) > 0 {
		return s.publicURLs[0]
	}
	return ""
}

// randomToken returns a 256-bit URL-safe random string.
func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails since Go 1.24
	return base64.RawURLEncoding.EncodeToString(b)
}

// hashToken is what gets stored, so a leaked database leaks no credentials.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
