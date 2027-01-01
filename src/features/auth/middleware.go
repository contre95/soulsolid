package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/hosting/respond"
	"github.com/gofiber/fiber/v3"
)

// Locals set by the middleware, also visible to templates.
const (
	localsUserID   = "UserID"
	localsUserName = "UserName"
)

// UserID returns the ID of the request's user.
func UserID(c fiber.Ctx) string {
	id, _ := c.Locals(localsUserID).(string)
	return id
}

// Middleware protects every route registered after it. With auth disabled it
// only assigns the local user.
func (s *Service) Middleware() fiber.Handler {
	return func(c fiber.Ctx) error {
		if !s.Enabled() {
			c.Locals(localsUserID, LocalUserID)
			return c.Next()
		}
		if token := c.Cookies(sessionCookieName); token != "" {
			user, err := s.store.UserBySession(c.Context(), hashToken(token), time.Now().Unix())
			switch {
			case err == nil:
				c.Locals(localsUserID, user.ID)
				c.Locals(localsUserName, user.DisplayName())
				return c.Next()
			case !errors.Is(err, ErrNoSession):
				return err
			}
		}
		// htmx gets a client-side redirect, browser navigation a real one and
		// API clients a 401.
		if respond.IsHTMX(c) {
			c.Set("HX-Redirect", "/auth/login")
			return c.SendStatus(fiber.StatusUnauthorized)
		}
		if c.Method() == fiber.MethodGet && strings.Contains(c.Get(fiber.HeaderAccept), fiber.MIMETextHTML) {
			return c.Redirect().Status(fiber.StatusFound).To("/auth/login?return_to=" + url.QueryEscape(c.OriginalURL()))
		}
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "authentication required"})
	}
}

type scopesKey struct{}

// ScopesFromContext returns the scopes of the token that passed BearerMiddleware.
func ScopesFromContext(ctx context.Context) access.Scopes {
	scopes, _ := ctx.Value(scopesKey{}).(access.Scopes)
	return scopes
}

// BearerMiddleware requires a valid API token, whether or not auth is enabled.
func (s *Service) BearerMiddleware(next http.Handler) http.Handler {
	unauthorized := func(w http.ResponseWriter, msg string) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="soulsolid"`)
		http.Error(w, msg, http.StatusUnauthorized)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
			unauthorized(w, "missing bearer token")
			return
		}
		scopes, err := s.Authenticate(r.Context(), parts[1])
		switch {
		case errors.Is(err, ErrInvalidAPIToken):
			unauthorized(w, "invalid or expired token")
		case err != nil:
			slog.Error("API token authentication failed", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		default:
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), scopesKey{}, scopes)))
		}
	})
}
