package hosting

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/contre95/soulsolid/src/features/auth"
	"github.com/contre95/soulsolid/src/features/config"
	"github.com/contre95/soulsolid/src/features/downloading"
	"github.com/contre95/soulsolid/src/features/importing"
	"github.com/contre95/soulsolid/src/features/jobs"
	"github.com/contre95/soulsolid/src/features/library"
	"github.com/contre95/soulsolid/src/features/lyrics"
	"github.com/contre95/soulsolid/src/features/merge"
	"github.com/contre95/soulsolid/src/features/metadata"
	"github.com/contre95/soulsolid/src/features/metrics"
	"github.com/contre95/soulsolid/src/features/playlists"
	"github.com/contre95/soulsolid/src/features/reorganize"
	"github.com/contre95/soulsolid/src/features/streaming"
	"github.com/contre95/soulsolid/src/features/ui"
	"github.com/contre95/soulsolid/src/hosting/respond"
	"github.com/contre95/soulsolid/src/music"
	mcppresenter "github.com/contre95/soulsolid/src/presenter/mcp"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/static"
	"github.com/gofiber/template/html/v3"
)

// Server is the HTTP server for the application.
type Server struct {
	app         *fiber.App
	port        uint32
	printRoutes bool
}

// NewServer creates a new HTTP server.
func NewServer(cfg *config.Manager, importingService *importing.Service, libraryService *library.Service, playlistsService *playlists.Service, downloadingService *downloading.Service, jobService *jobs.Service, tagService *metadata.Service, lyricsService *lyrics.Service, metricsService *metrics.Service, reorganizeService *reorganize.Service, streamingService *streaming.Service, mergeService *merge.Service, authService *auth.Service) *Server {
	engine := html.New("./views", ".html")
	engine.Debug(cfg.Get().Logger.Level == "debug")
	// Add custom template functions
	engine.AddFunc("isDebug", func() bool {
		return cfg.Get().Logger.HTMXDebug
	})
	engine.AddFunc("add", func(a, b int) int {
		return a + b
	})

	engine.AddFunc("duration", func(seconds int) string {
		if seconds == 0 {
			return "0:00"
		}
		minutes := seconds / 60
		remainingSeconds := seconds % 60
		return fmt.Sprintf("%d:%02d", minutes, remainingSeconds)
	})
	engine.AddFunc("formatDuration", func(seconds int) string {
		if seconds == 0 {
			return "0 min"
		}
		hours := seconds / 3600
		minutes := (seconds % 3600) / 60
		if hours > 0 {
			return fmt.Sprintf("%d hr %d min", hours, minutes)
		}
		return fmt.Sprintf("%d min", minutes)
	})
	engine.AddFunc("totalDuration", func(tracks []*music.Track) string {
		totalSeconds := 0
		for _, track := range tracks {
			totalSeconds += track.Metadata.Duration
		}
		if totalSeconds == 0 {
			return "0 min"
		}
		hours := totalSeconds / 3600
		minutes := (totalSeconds % 3600) / 60
		if hours > 0 {
			return fmt.Sprintf("%d hr %d min", hours, minutes)
		}
		return fmt.Sprintf("%d min", minutes)
	})

	engine.AddFunc("capitalize", func(s string) string {
		return strings.Title(strings.ToLower(s))
	})
	engine.AddFunc("pathBase", filepath.Base)
	engine.AddFunc("urlEncode", url.QueryEscape)

	app := fiber.New(fiber.Config{
		Views: engine,
		ErrorHandler: func(c fiber.Ctx, err error) error {
			status := responseStatus(c, err)
			if status >= fiber.StatusInternalServerError {
				slog.Error("Internal Server Error", "error", err)
			}
			return c.Status(status).SendString(err.Error())
		},
		AppName:           "Soulsolid",
		BodyLimit:         1000 * 1024 * 1024, // ~1GB limit for file uploads
		PassLocalsToViews: true,
		Immutable:         true,
		// Every c.Bind() call validates the bound struct's `validate` tags.
		StructValidator: respond.NewValidator(),
	})

	// Add middleware
	// Recover from handler panics with a 500 instead of killing the process.
	app.Use(recover.New(recover.Config{EnableStackTrace: true}))
	app.Use(HTMXMiddleware())
	app.Use(LogAllRequestsMiddleware())

	app.Use(func(c fiber.Ctx) error {
		version := os.Getenv("IMAGE_TAG")
		if version == "" {
			version = "dev"
		}
		cfgData := cfg.Get()
		downloaders := make(map[string]any)
		for _, plugin := range cfgData.Downloaders.Plugins {
			downloaders[plugin.Name] = struct{ Name, Icon string }{Name: plugin.Name, Icon: plugin.Icon}
		}
		c.Locals("Version", version)
		c.Locals("Downloaders", downloaders)
		return c.Next()
	})

	app.Use("/", static.New("./public"))
	app.Use("/node_modules", static.New("./node_modules"))
	app.Get("/health", func(c fiber.Ctx) error {
		return c.SendString("OK")
	})

	// Login and MCP (which has its own token auth) go before the session
	// middleware; every route registered after it needs a signed-in user.
	authService.RegisterLoginRoutes(app)
	if cfg.Get().MCP.Enabled {
		version := os.Getenv("IMAGE_TAG")
		if version == "" {
			version = "dev"
		}
		mcppresenter.RegisterRoutes(app, version, authService,
			libraryService, playlistsService, importingService, downloadingService, jobService,
			tagService, lyricsService, mergeService, reorganizeService, cfg)
		slog.Info("MCP server enabled", "path", "/mcp")
	}
	app.Use(authService.Middleware())

	uiHandler := ui.NewHandler(cfg)

	// Route registration order matters: Fiber matches routes in registration order.
	// More specific routes (literal path segments) must be registered before wildcard
	// parameter routes that share the same prefix. For example, lyrics registers
	// GET /tag/:trackId/lyrics before metadata registers GET /tag/:trackId/:provider,
	// otherwise the wildcard captures /lyrics requests first.
	importing.RegisterRoutes(app, importingService)
	library.RegisterRoutes(app, libraryService)
	playlists.RegisterRoutes(app, playlistsService)
	ui.RegisterRoutes(app, uiHandler)
	config.RegisterRoutes(app, cfg)
	jobs.RegisterRoutes(app, jobService)
	metricsHandler := metrics.NewHandler(metricsService)
	metrics.RegisterRoutes(app, metricsHandler)
	downloading.RegisterRoutes(app, downloadingService)
	lyricsHandler := lyrics.NewHandler(lyricsService, tagService)
	lyrics.RegisterRoutes(app, lyricsHandler)
	metadata.RegisterRoutes(app, tagService)
	reorganizeHandler := reorganize.NewHandler(reorganizeService, cfg)
	reorganize.RegisterRoutes(app, reorganizeHandler)
	merge.RegisterRoutes(app, mergeService)
	streaming.RegisterRoutes(app, streamingService)
	authService.RegisterTokenRoutes(app)

	return &Server{app: app, port: cfg.Get().Server.Port, printRoutes: cfg.Get().Server.PrintRoutes}
}

// Start starts the HTTP server.
func (s *Server) Start() error {
	return s.app.Listen(":"+fmt.Sprint(s.port), fiber.ListenConfig{
		DisableStartupMessage: true,
		EnablePrintRoutes:     s.printRoutes,
	})
}

// Shutdown gracefully shuts down the server.
func (s *Server) Shutdown() error {
	return s.app.Shutdown()
}
