package auth

import "github.com/gofiber/fiber/v3"

// RegisterLoginRoutes mounts the login endpoints. Register them before
// Middleware, so signed-out browsers can reach them.
func (s *Service) RegisterLoginRoutes(app *fiber.App) {
	if !s.Enabled() {
		return
	}
	app.Get("/auth/login", s.login)
	app.Get("/auth/callback", s.callback)
	app.Get("/auth/logout", s.logout)
	if s.cfg.Get().Auth.OIDC.CIMD {
		app.Get(clientMetadataPath, s.clientMetadata)
	}
}

// RegisterTokenRoutes mounts token management. Register them after Middleware.
func (s *Service) RegisterTokenRoutes(app *fiber.App) {
	app.Get("/settings/tokens", s.listTokens)
	app.Post("/settings/tokens", s.createToken)
	app.Put("/settings/tokens/:id", s.updateToken)
	app.Delete("/settings/tokens/:id", s.revokeToken)
}
