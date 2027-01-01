// Package mcp mounts Soulsolid's MCP server at /mcp. The tools are implemented
// by each feature next to its HTTP handlers, over the same service.
package mcp

import (
	"net/http"
	"sync"

	"github.com/contre95/soulsolid/src/access"
	"github.com/contre95/soulsolid/src/features/auth"
	"github.com/contre95/soulsolid/src/presenter/mcp/tool"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxRequestBody caps JSON-RPC requests, far below the app's upload limit.
const maxRequestBody = 1 << 20

// Registrar is a feature that has MCP tools.
type Registrar interface {
	RegisterMCPTools(*tool.Server)
}

// NewServer builds an MCP server with the tools that scopes cover.
func NewServer(version string, scopes access.Scopes, registrars ...Registrar) *mcpsdk.Server {
	srv := &tool.Server{
		MCP:    mcpsdk.NewServer(&mcpsdk.Implementation{Name: "soulsolid", Version: version}, nil),
		Scopes: scopes,
	}
	for _, r := range registrars {
		r.RegisterMCPTools(srv)
	}
	return srv.MCP
}

// RegisterRoutes mounts the Streamable HTTP endpoint at /mcp, authenticated by
// API token. It is stateless so that every request gets exactly the tools of the
// token it carries. Register it before the session middleware.
func RegisterRoutes(app *fiber.App, version string, authService *auth.Service, registrars ...Registrar) {
	var mu sync.Mutex
	servers := map[string]*mcpsdk.Server{} // by scopes

	handler := mcpsdk.NewStreamableHTTPHandler(func(r *http.Request) *mcpsdk.Server {
		scopes := auth.ScopesFromContext(r.Context())
		mu.Lock()
		defer mu.Unlock()
		srv, ok := servers[scopes.String()]
		if !ok {
			srv = NewServer(version, scopes, registrars...)
			servers[scopes.String()] = srv
		}
		return srv
	}, &mcpsdk.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		MaxRequestBodyBytes: maxRequestBody,
		// DNS rebinding can't get past the bearer token, and the check would
		// reject a reverse proxy on localhost that keeps the public Host.
		DisableLocalhostProtection: true,
	})

	app.All("/mcp", adaptor.HTTPHandler(authService.BearerMiddleware(handler)))
}
