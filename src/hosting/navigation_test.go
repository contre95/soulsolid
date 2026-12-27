package hosting

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gofiber/template/html/v3"
)

// The sidebar is the only menu, on desktop and phones, so every section has to
// be reachable from it.
func TestSidebarLinksEverySection(t *testing.T) {
	engine := html.New("../../views", ".html")
	engine.AddFunc("capitalize", func(s string) string { return s })
	// The other templates need these to parse.
	for _, name := range []string{"isDebug", "add", "duration", "formatDuration", "totalDuration", "pathBase", "urlEncode"} {
		engine.AddFunc(name, func(...any) string { return "" })
	}

	var out bytes.Buffer
	data := map[string]any{
		"Version":     "test",
		"Downloaders": map[string]any{"dummy": struct{ Name, Icon string }{Name: "dummy"}},
	}
	if err := engine.Render(&out, "sidebar", data); err != nil {
		t.Fatal(err)
	}

	for _, href := range []string{
		"/dashboard", "/library", "/playlists", "/import", "/downloads?downloader=dummy",
		"/analyze", "/analyze/metadata", "/analyze/lyrics", "/analyze/files", "/analyze/merge",
		"/jobs", "/settings",
	} {
		if !strings.Contains(out.String(), `href="`+href+`" class="nav-link"`) {
			t.Errorf("sidebar has no link to %s", href)
		}
	}
}
