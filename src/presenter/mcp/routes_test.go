package mcp_test

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/features/auth"
	"github.com/contre95/soulsolid/src/features/config"
	"github.com/contre95/soulsolid/src/features/downloading"
	"github.com/contre95/soulsolid/src/features/importing"
	"github.com/contre95/soulsolid/src/features/jobs"
	"github.com/contre95/soulsolid/src/features/library"
	"github.com/contre95/soulsolid/src/features/lyrics"
	"github.com/contre95/soulsolid/src/features/merge"
	"github.com/contre95/soulsolid/src/features/metadata"
	"github.com/contre95/soulsolid/src/features/playlists"
	"github.com/contre95/soulsolid/src/features/reorganize"
	"github.com/contre95/soulsolid/src/infra/database"
	mcppresenter "github.com/contre95/soulsolid/src/presenter/mcp"
	"github.com/gofiber/fiber/v3"
)

func newApp(t *testing.T) (*fiber.App, *auth.Service) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	yaml := "libraryPath: " + dir + "/music\ndownloadPath: " + dir + "/downloads\ndatabase:\n  path: " + dir + "/library.db\n"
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
	authService, err := auth.NewService(context.Background(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	// Every registrar, so a tool whose schema can't be built fails here. Only
	// playlists and config are called, the others can stay empty.
	mcppresenter.RegisterRoutes(app, "test", authService,
		&library.Service{}, playlists.NewService(db, db, cfg), &importing.Service{}, &downloading.Service{}, &jobs.Service{},
		&metadata.Service{}, &lyrics.Service{}, &merge.Service{}, &reorganize.Service{}, cfg)
	return app, authService
}

func newToken(t *testing.T, s *auth.Service, scopes ...access.Scope) string {
	t.Helper()
	req := auth.TokenRequest{Name: "test", Expires: time.Now().Add(time.Hour)}
	for _, scope := range scopes {
		req.Scopes = append(req.Scopes, string(scope))
	}
	token, err := s.CreateAPIToken(context.Background(), auth.LocalUserID, req)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func rpc(t *testing.T, app *fiber.App, token, method, params string) (int, string) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + params + `}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(out)
}

func call(t *testing.T, app *fiber.App, token, name, args string) string {
	t.Helper()
	_, out := rpc(t, app, token, "tools/call", `{"name":"`+name+`","arguments":`+args+`}`)
	return out
}

func TestRequiresValidToken(t *testing.T) {
	app, _ := newApp(t)
	for _, token := range []string{"", "soulsolid_nope", "garbage"} {
		if status, _ := rpc(t, app, token, "tools/list", "{}"); status != 401 {
			t.Errorf("token %q: status = %d, want 401", token, status)
		}
	}
}

func TestRevokedTokenStopsWorking(t *testing.T) {
	app, authService := newApp(t)
	token := newToken(t, authService, access.LibraryRead)
	if status, out := rpc(t, app, token, "tools/list", "{}"); status != 200 {
		t.Fatalf("status = %d: %s", status, out)
	}
	tokens, err := authService.ListAPITokens(context.Background(), auth.LocalUserID)
	if err != nil || len(tokens) != 1 || tokens[0].LastUsed == 0 {
		t.Fatalf("tokens = %v, err = %v", tokens, err)
	}
	if err := authService.RevokeAPIToken(context.Background(), tokens[0].ID, auth.LocalUserID); err != nil {
		t.Fatal(err)
	}
	if status, _ := rpc(t, app, token, "tools/list", "{}"); status != 401 {
		t.Errorf("status after revoke = %d, want 401", status)
	}
}

func TestToolsFollowScopes(t *testing.T) {
	app, authService := newApp(t)

	_, all := rpc(t, app, newToken(t, authService, access.All()...), "tools/list", "{}")
	for _, name := range []string{"search_library", "delete_track", "update_track_tags", "merge_tracks", "download_track", "import_path", "update_settings"} {
		if !strings.Contains(all, `"name":"`+name+`"`) {
			t.Errorf("all scopes: %s is missing", name)
		}
	}

	reader := newToken(t, authService, access.PlaylistsRead)
	_, list := rpc(t, app, reader, "tools/list", "{}")
	if !strings.Contains(list, `"name":"list_playlists"`) || strings.Contains(list, `"name":"create_playlist"`) || strings.Contains(list, `"name":"search_library"`) {
		t.Errorf("playlists:read got the wrong tools: %s", list)
	}
	// A tool that isn't listed can't be called either.
	if out := call(t, app, reader, "create_playlist", `{"name":"x"}`); !strings.Contains(out, "unknown tool") {
		t.Errorf("create_playlist without scope: %s", out)
	}

	writer := newToken(t, authService, access.PlaylistsRead, access.PlaylistsWrite)
	call(t, app, writer, "create_playlist", `{"name":"Road trip"}`)
	if out := call(t, app, writer, "list_playlists", `{}`); !strings.Contains(out, "Road trip") {
		t.Errorf("created playlist not listed: %s", out)
	}
}

// Removing files through the import queue needs library:delete as well.
func TestQueueDeleteNeedsDeleteScope(t *testing.T) {
	app, authService := newApp(t)
	token := newToken(t, authService, access.ImportsWrite)
	for _, action := range []string{"delete", "replace"} {
		if out := call(t, app, token, "resolve_queue_item", `{"id":"x","action":"`+action+`"}`); !strings.Contains(out, "library:delete") {
			t.Errorf("%s: %s", action, out)
		}
	}
}

func TestSettings(t *testing.T) {
	app, authService := newApp(t)
	token := newToken(t, authService, access.ConfigRead, access.ConfigWrite)

	for _, key := range []string{"libraryPath", "downloadPath", "auth.enabled", "mcp.enabled"} {
		if out := call(t, app, token, "update_settings", `{"settings":{"`+key+`":"false"}}`); !strings.Contains(out, "unsupported setting") {
			t.Errorf("%s should be rejected: %s", key, out)
		}
	}
	if out := call(t, app, token, "update_settings", `{"settings":{"import.paths.default_path":"../x"}}`); !strings.Contains(out, "relative path") {
		t.Errorf("escaping template should be rejected: %s", out)
	}
	call(t, app, token, "update_settings", `{"settings":{"import.duplicates":"skip"}}`)
	if out := call(t, app, token, "get_config", `{}`); !strings.Contains(out, `\"Duplicates\":\"skip\"`) {
		t.Errorf("setting not applied: %s", out)
	}
}
