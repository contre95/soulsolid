package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/contre95/soulsolid/src/access"
	"github.com/google/uuid"
)

const (
	tokenPrefix        = "soulsolid_"
	maxTokenNameLength = 100
)

// APIToken is a long-lived, scoped credential. Only its hash is stored.
type APIToken struct {
	ID       string
	UserID   string
	Name     string
	Hash     string
	Suffix   string // last characters, to tell tokens apart
	Scopes   access.Scopes
	Created  int64 // POSIX seconds
	Expires  int64 // POSIX seconds, 0 = never
	LastUsed int64 // POSIX seconds, 0 = never
}

// MaskedToken stands in for the raw token.
func (t *APIToken) MaskedToken() string { return tokenPrefix + "…" + t.Suffix }

// TokenRequest is what a user chooses when creating or editing a token.
type TokenRequest struct {
	Name    string // only used on create
	Scopes  []string
	Expires time.Time // zero = never
}

// TokenErrors maps a TokenRequest field to what is wrong with it.
type TokenErrors map[string]string

func (TokenErrors) Error() string { return "invalid token request" }

func validateGrant(req TokenRequest, now time.Time, errs TokenErrors) access.Scopes {
	scopes := access.Parse(strings.Join(req.Scopes, " "))
	if len(scopes) == 0 || len(scopes) != len(req.Scopes) {
		errs["scopes"] = "Select at least one valid permission"
	}
	if !req.Expires.IsZero() && !req.Expires.After(now) {
		errs["expires"] = "The expiry date must be in the future"
	}
	return scopes
}

func unixOrNever(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// CreateAPIToken mints a token and returns it; it cannot be recovered later.
// An invalid request returns TokenErrors.
func (s *Service) CreateAPIToken(ctx context.Context, userID string, req TokenRequest) (string, error) {
	now := time.Now()
	errs := TokenErrors{}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > maxTokenNameLength {
		errs["name"] = "Name is required, up to 100 characters"
	}
	scopes := validateGrant(req, now, errs)
	if len(errs) > 0 {
		return "", errs
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // never fails since Go 1.24
	raw := tokenPrefix + hex.EncodeToString(secret)
	return raw, s.store.AddAPIToken(ctx, &APIToken{
		ID:      uuid.NewString(),
		UserID:  userID,
		Name:    name,
		Hash:    hashToken(raw),
		Suffix:  raw[len(raw)-4:],
		Scopes:  scopes,
		Created: now.Unix(),
		Expires: unixOrNever(req.Expires),
	})
}

// UpdateAPIToken changes what a token may do and until when.
func (s *Service) UpdateAPIToken(ctx context.Context, userID, id string, req TokenRequest) error {
	errs := TokenErrors{}
	scopes := validateGrant(req, time.Now(), errs)
	if len(errs) > 0 {
		return errs
	}
	return s.store.UpdateAPIToken(ctx, &APIToken{ID: id, UserID: userID, Scopes: scopes, Expires: unixOrNever(req.Expires)})
}

// ListAPITokens returns the user's tokens.
func (s *Service) ListAPITokens(ctx context.Context, userID string) ([]*APIToken, error) {
	return s.store.ListAPITokens(ctx, userID)
}

// RevokeAPIToken deletes one of the user's tokens.
func (s *Service) RevokeAPIToken(ctx context.Context, id, userID string) error {
	return s.store.DeleteAPIToken(ctx, id, userID)
}

// Authenticate resolves a raw token to its scopes. With auth disabled only the
// local user's tokens work, and with auth enabled they stop working, so a token
// made while anyone could reach the app doesn't survive turning login on.
func (s *Service) Authenticate(ctx context.Context, raw string) (access.Scopes, error) {
	if !strings.HasPrefix(raw, tokenPrefix) {
		return nil, ErrInvalidAPIToken
	}
	token, err := s.store.UseAPIToken(ctx, hashToken(raw), time.Now().Unix())
	if err != nil {
		return nil, err
	}
	if (token.UserID == LocalUserID) == s.Enabled() {
		return nil, ErrInvalidAPIToken
	}
	return token.Scopes, nil
}
