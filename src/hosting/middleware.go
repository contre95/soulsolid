package hosting

import (
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/contre95/soulsolid/src/hosting/respond"
	"github.com/gofiber/fiber/v3"
)

// responseStatus is the status the client will get. A returned error has not
// reached fiber's error handler yet, so the response does not carry it.
func responseStatus(c fiber.Ctx, err error) int {
	if err == nil {
		return c.Response().StatusCode()
	}
	var fiberError *fiber.Error
	if errors.As(err, &fiberError) {
		return fiberError.Code
	}
	return fiber.StatusInternalServerError
}

// HTMXMiddleware creates middleware for logging HTMX requests
func HTMXMiddleware() fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()

		// Check if this is an HTMX request
		isHTMX := respond.IsHTMX(c)

		// Process the request
		err := c.Next()

		// Log HTMX-specific information (skip high-frequency paths to prevent spam)
		if isHTMX {
			path := c.Path()
			if strings.Contains(path, "/jobs/list") || strings.Contains(path, "/jobs/count") || strings.Contains(path, "/queue/count") {
				return err // skip logging for polling endpoints
			}
			duration := time.Since(start)

			slog.Debug("HTMX request",
				"method", c.Method(),
				"path", c.Path(),
				"status", responseStatus(c, err),
				"duration", duration.String(),
				"hx_trigger", c.Get("HX-Trigger"),
				"hx_target", c.Get("HX-Target"),
				"hx_current_url", c.Get("HX-Current-URL"),
				"user_agent", c.Get("User-Agent"),
			)
		}

		return err
	}
}

// LogAllRequestsMiddleware logs all requests with HTMX context
func LogAllRequestsMiddleware() fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()

		isHTMX := respond.IsHTMX(c)
		requestType := "normal"
		if isHTMX {
			requestType = "htmx"
		}

		err := c.Next()

		duration := time.Since(start)
		status := responseStatus(c, err)

		attrs := []any{
			"type", requestType,
			"method", c.Method(),
			"path", c.Path(),
			"status", status,
			"duration", duration.String(),
		}

		// A 4xx is the client's problem, not a server fault: handlers 404 by
		// design (a queued track with no embedded cover, say), so only 5xx
		// earns ERROR.
		switch {
		case status >= 500:
			slog.Error("HTTP request", append(attrs, "error", err)...)
		case status >= 400:
			slog.Warn("HTTP request", append(attrs, "error", err)...)
		default:
			slog.Debug("HTTP request", attrs...)
		}
		return err
	}
}
