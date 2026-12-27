package auth_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/contre95/soulsolid/src/features/auth"
	"github.com/contre95/soulsolid/src/features/config"
	"github.com/contre95/soulsolid/src/infra/database"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/gofiber/fiber/v3"
)

// fakeProvider is a minimal OpenID Connect provider. nonce is what it puts in
// the next ID token.
func fakeProvider(t *testing.T, nonce *string) *httptest.Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var out any
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			out = map[string]any{"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize", "token_endpoint": srv.URL + "/token", "jwks_uri": srv.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}}
		case "/keys":
			out = jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Algorithm: "RS256", Use: "sig"}}}
		case "/token":
			idToken, err := jwt.Signed(signer).Claims(map[string]any{"iss": srv.URL, "sub": "alice", "aud": "soulsolid", "nonce": *nonce, "name": "Alice", "exp": time.Now().Add(time.Hour).Unix()}).Serialize()
			if err != nil {
				t.Error(err)
			}
			out = map[string]any{"access_token": "a", "token_type": "Bearer", "id_token": idToken}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOIDCLogin(t *testing.T) {
	var nonce string
	provider := fakeProvider(t, &nonce)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := "libraryPath: " + dir + "/music\ndownloadPath: " + dir + "/downloads\ndatabase:\n  path: " + dir + "/library.db\n" +
		"auth:\n  enabled: true\n  publicURLs: [\"http://music.test\"]\n  oidc:\n    issuer: " + provider.URL + "\n    clientID: soulsolid\n    clientSecret: s\n"
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.NewSqliteLibrary(cfg.Get().Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	service, err := auth.NewService(context.Background(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	service.RegisterLoginRoutes(app)
	app.Use(service.Middleware())
	app.Get("/library", func(c fiber.Ctx) error { return c.SendString(auth.UserID(c)) })

	do := func(target, accept string, cookies []*http.Cookie) *http.Response {
		req := httptest.NewRequest("GET", target, nil)
		req.Host = "music.test"
		req.Header.Set("Accept", accept)
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	if res := do("/library", "application/json", nil); res.StatusCode != 401 {
		t.Errorf("API request without session: %d, want 401", res.StatusCode)
	}
	if res := do("/library", "text/html", nil); res.Header.Get("Location") != "/auth/login?return_to=%2Flibrary" {
		t.Errorf("browser without session redirected to %q", res.Header.Get("Location"))
	}

	login := do("/auth/login?return_to=%2Flibrary", "text/html", nil)
	target, err := url.Parse(login.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state := target.Query().Get("state")
	nonce = target.Query().Get("nonce")

	if res := do("/auth/callback?code=c&state=wrong", "text/html", login.Cookies()); res.StatusCode != 400 {
		t.Errorf("wrong state: %d, want 400", res.StatusCode)
	}
	callback := do("/auth/callback?code=c&state="+state, "text/html", login.Cookies())
	if callback.StatusCode != 302 || callback.Header.Get("Location") != "/library" {
		t.Fatalf("callback: %d to %q", callback.StatusCode, callback.Header.Get("Location"))
	}
	session := callback.Cookies()
	if res := do("/library", "text/html", session); res.StatusCode != 200 {
		t.Errorf("with session: %d, want 200", res.StatusCode)
	}
	do("/auth/logout", "text/html", session)
	if res := do("/library", "application/json", session); res.StatusCode != 401 {
		t.Errorf("after logout: %d, want 401", res.StatusCode)
	}
}
