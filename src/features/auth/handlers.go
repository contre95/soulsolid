package auth

import (
	"encoding/base64"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
)

const (
	sessionCookieName = "soulsolid_session"
	sessionTTL        = 30 * 24 * time.Hour
	// flowCookieName holds state, nonce and PKCE verifier during the round trip
	// to the provider.
	flowCookieName     = "soulsolid_oidc_flow"
	flowTTL            = 10 * time.Minute
	clientMetadataPath = "/auth/client-metadata.json"
)

// clientMetadataURL is the client_id under CIMD: the URL the document is served at.
func clientMetadataURL(publicURL string) string {
	return strings.TrimRight(publicURL, "/") + clientMetadataPath
}

// clientMetadata serves the Client ID Metadata Document.
func (s *Service) clientMetadata(c fiber.Ctx) error {
	publicURL := s.publicURL(c.Host())
	return c.JSON(fiber.Map{
		"client_id":                  clientMetadataURL(publicURL),
		"client_name":                "Soulsolid",
		"redirect_uris":              []string{publicURL + "/auth/callback"},
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code"},
		"response_types":             []string{"code"},
	})
}

// login starts the authorization code flow.
func (s *Service) login(c fiber.Ctx) error {
	publicURL := s.publicURL(c.Host())
	state, nonce, verifier := randomToken(), randomToken(), oauth2.GenerateVerifier()
	returnTo := base64.RawURLEncoding.EncodeToString([]byte(sameOriginPath(c.Query("return_to"))))
	s.setCookie(c, flowCookieName, state+"."+nonce+"."+verifier+"."+returnTo, flowTTL)
	target := s.oauthConfig(publicURL).AuthCodeURL(state, oauth2.SetAuthURLParam("nonce", nonce), oauth2.S256ChallengeOption(verifier))
	return c.Redirect().Status(fiber.StatusFound).To(target)
}

// sameOriginPath keeps return_to from being used as an open redirect.
func sameOriginPath(raw string) string {
	// Browsers treat a backslash as a slash, so "/\host" would leave the site.
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.Contains(raw, "\\") {
		return "/"
	}
	if u, err := url.Parse(raw); err != nil || u.Host != "" || u.Scheme != "" {
		return "/"
	}
	return raw
}

// callback finishes the flow: check state, exchange the code, verify the ID
// token and open a session.
func (s *Service) callback(c fiber.Ctx) error {
	flow := strings.SplitN(c.Cookies(flowCookieName), ".", 4)
	s.setCookie(c, flowCookieName, "", -time.Hour)
	if len(flow) != 4 || c.Query("state") == "" || c.Query("state") != flow[0] {
		return c.Status(fiber.StatusBadRequest).SendString("Login expired or state mismatch, go to /auth/login to try again.")
	}
	nonce, verifier := flow[1], flow[2]
	returnTo := "/"
	if b, err := base64.RawURLEncoding.DecodeString(flow[3]); err == nil {
		returnTo = sameOriginPath(string(b))
	}
	fail := func(msg string, err error) error {
		slog.Error("Login failed: "+msg, "error", err)
		return c.Status(fiber.StatusBadGateway).SendString("Login failed: " + msg)
	}
	if e := c.Query("error"); e != "" {
		return fail("the identity provider returned an error", fiber.NewError(fiber.StatusBadGateway, e+" "+c.Query("error_description")))
	}

	publicURL := s.publicURL(c.Host())
	token, err := s.oauthConfig(publicURL).Exchange(c.Context(), c.Query("code"), oauth2.VerifierOption(verifier))
	if err != nil {
		return fail("could not exchange the authorization code", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		return fail("the identity provider returned no id_token", nil)
	}
	idToken, err := s.verifiers[publicURL].Verify(c.Context(), rawIDToken)
	if err != nil {
		return fail("invalid id token", err)
	}
	if idToken.Nonce != nonce {
		return fail("id token nonce mismatch", nil)
	}
	var claims struct {
		Email             string `json:"email"`
		Name              string `json:"name"`
		PreferredUsername string `json:"preferred_username"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return fail("could not read the id token", err)
	}
	if claims.Name == "" {
		claims.Name = claims.PreferredUsername
	}

	now := time.Now()
	user, err := s.store.UpsertUser(c.Context(), &User{
		ID: uuid.NewString(), Issuer: idToken.Issuer, Subject: idToken.Subject,
		Email: claims.Email, Name: claims.Name, Created: now.Unix(),
	})
	if err != nil {
		return err
	}
	session := randomToken()
	if err := s.store.AddSession(c.Context(), hashToken(session), user.ID, now.Add(sessionTTL).Unix()); err != nil {
		return err
	}
	// Logins are rare, so clean up expired sessions on them.
	if err := s.store.DeleteExpiredSessions(c.Context(), now.Unix()); err != nil {
		slog.Warn("Could not delete expired sessions", "error", err)
	}
	s.setCookie(c, sessionCookieName, session, sessionTTL)
	return c.Redirect().Status(fiber.StatusFound).To(returnTo)
}

// logout ends the session. It shows a page instead of going back to the
// provider, which could sign the user straight in again.
func (s *Service) logout(c fiber.Ctx) error {
	if token := c.Cookies(sessionCookieName); token != "" {
		if err := s.store.DeleteSession(c.Context(), hashToken(token)); err != nil {
			return err
		}
	}
	s.setCookie(c, sessionCookieName, "", -time.Hour)
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	return c.SendString(`<!DOCTYPE html><title>Signed out</title><p>Signed out of Soulsolid. <a href="/auth/login">Sign in again</a></p>`)
}

// setCookie sets a cookie; a negative ttl deletes it.
func (s *Service) setCookie(c fiber.Ctx, name, value string, ttl time.Duration) {
	c.Cookie(&fiber.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		Expires:  time.Now().Add(ttl),
		HTTPOnly: true,
		Secure:   strings.HasPrefix(s.publicURL(c.Host()), "https://"),
		SameSite: fiber.CookieSameSiteLaxMode,
	})
}
