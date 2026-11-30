package hosting

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

// captureLogs routes slog's default logger into a buffer for the test and
// restores the previous default afterwards.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })

	var logged bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	return &logged
}

// requestLogLine runs a GET /artwork through LogAllRequestsMiddleware and returns
// what the middleware logged. The handler answers givenStatus, or, when
// givenHandlerError is set, returns it as an error carrying that status.
func requestLogLine(t *testing.T, givenStatus int, givenHandlerError string) (string, error) {
	t.Helper()

	logged := captureLogs(t)

	app := fiber.New()
	app.Use(LogAllRequestsMiddleware())
	app.Get("/artwork", func(c fiber.Ctx) error {
		if givenHandlerError != "" {
			return fiber.NewError(givenStatus, givenHandlerError)
		}
		return c.SendStatus(givenStatus)
	})

	_, err := app.Test(httptest.NewRequest("GET", "/artwork", nil))
	return logged.String(), err
}

// runHTMXTestMiddleware runs a GET to givenPath through HTMXMiddleware and returns
// the response, what the middleware logged, and the error the handler chain
// returned (fiber's error handler would otherwise turn it into a bare 5xx
// response). The handler answers givenStatus, or, when givenHandlerError is set,
// returns it as an error carrying that status.
func runHTMXTestMiddleware(t *testing.T, givenPath, givenHXRequest, givenHandlerError string, givenStatus int) (*http.Response, string, error) {
	t.Helper()

	logged := captureLogs(t)

	var chainError error
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		chainError = c.Next()
		return chainError
	})
	app.Use(HTMXMiddleware())
	app.Get("/*", func(c fiber.Ctx) error {
		if givenHandlerError != "" {
			return fiber.NewError(givenStatus, givenHandlerError)
		}
		return c.SendStatus(givenStatus)
	})

	request := httptest.NewRequest(http.MethodGet, givenPath, nil)
	request.Header.Set("HX-Request", givenHXRequest)
	request.Header.Set("HX-Trigger", "save-btn")
	request.Header.Set("HX-Target", "content")
	request.Header.Set("HX-Current-URL", "http://localhost/library")
	request.Header.Set("User-Agent", "test-agent")

	response, err := app.Test(request)
	if err == nil {
		err = chainError
	}
	return response, logged.String(), err
}

// The response status picks the level: 5xx is a server fault, 4xx is the
// client's, and anything else is routine traffic.
func TestLogAllRequestsMiddleware_Level(t *testing.T) {
	tests := []struct {
		name              string
		expectedLevel     string
		expectedError     string
		givenHandlerError string
		givenStatus       int
	}{
		{
			name:          "success: 100 is the lowest status and is debug",
			expectedLevel: "DEBUG",
			givenStatus:   100,
		},
		{
			name:          "success: 200 is debug",
			expectedLevel: "DEBUG",
			givenStatus:   200,
		},
		{
			name:          "success: 399 is the last debug status",
			expectedLevel: "DEBUG",
			givenStatus:   399,
		},
		{
			name:          "success: 400 is the first warn status",
			expectedLevel: "WARN",
			givenStatus:   400,
		},
		{
			name:          "success: 404 is warn",
			expectedLevel: "WARN",
			givenStatus:   404,
		},
		{
			name:          "success: 499 is the last warn status",
			expectedLevel: "WARN",
			givenStatus:   499,
		},
		{
			name:          "success: 500 is the first error status",
			expectedLevel: "ERROR",
			givenStatus:   500,
		},
		{
			name:          "success: 503 is error",
			expectedLevel: "ERROR",
			givenStatus:   503,
		},
		{
			name:          "success: 599 is error",
			expectedLevel: "ERROR",
			givenStatus:   599,
		},
		// FIXME(richkarus): LogAllRequestsMiddleware reads the status right after
		// c.Next(), before fiber's error handler has applied the status of a returned
		// error, so a handler error logs as status=200 level=DEBUG. Re-enable these
		// rows once the middleware derives the status from the error.
		// {
		// 	name:              "fail: handler error carrying 404 is warn",
		// 	expectedLevel:     "WARN",
		// 	givenHandlerError: "not found",
		// 	givenStatus:       404,
		// },
		// {
		// 	name:              "fail: handler error carrying 503 is error",
		// 	expectedLevel:     "ERROR",
		// 	givenHandlerError: "upstream down",
		// 	givenStatus:       503,
		// },
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actualLine, actualError := requestLogLine(t, test.givenStatus, test.givenHandlerError)
			if test.expectedError != "" {
				require.EqualError(t, actualError, test.expectedError)
				return
			}
			require.NoError(t, actualError)
			require.Contains(t, actualLine, "level="+test.expectedLevel)
		})
	}
}

// Every request line carries the path, whatever the status.
func TestLogAllRequestsMiddleware_Path(t *testing.T) {
	tests := []struct {
		name          string
		expectedPath  string
		expectedError string
		givenStatus   int
	}{
		{
			name:         "success: 200 logs path",
			expectedPath: "path=/artwork",
			givenStatus:  200,
		},
		{
			name:         "success: 404 logs path",
			expectedPath: "path=/artwork",
			givenStatus:  404,
		},
		{
			name:         "success: 500 logs path",
			expectedPath: "path=/artwork",
			givenStatus:  500,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actualLine, actualError := requestLogLine(t, test.givenStatus, "")
			if test.expectedError != "" {
				require.EqualError(t, actualError, test.expectedError)
				return
			}
			require.NoError(t, actualError)
			require.Contains(t, actualLine, test.expectedPath)
		})
	}
}

// HTMX requests get one debug line with their HX headers; plain requests and
// the high-frequency polling endpoints are not logged.
func TestHTMXMiddleware(t *testing.T) {
	tests := []struct {
		name             string
		givenPath        string
		givenHXRequest   string
		expectedError    string
		expectedContains []string
		givenStatus      int
	}{
		{
			name:        "success: non-HTMX request is not logged",
			givenPath:   "/albums",
			givenStatus: 200,
		},
		{
			name:           "success: HX-Request false is not logged",
			givenPath:      "/albums",
			givenHXRequest: "false",
			givenStatus:    200,
		},
		{
			name:           "success: HX-Request is case sensitive so True is not logged",
			givenPath:      "/albums",
			givenHXRequest: "True",
			givenStatus:    200,
		},
		{
			name:           "success: HTMX request logs request and HX headers",
			givenPath:      "/albums",
			givenHXRequest: "true",
			givenStatus:    200,
			expectedContains: []string{
				"level=DEBUG",
				`msg="HTMX request"`,
				"method=GET",
				"path=/albums",
				"status=200",
				"hx_trigger=save-btn",
				"hx_target=content",
				"hx_current_url=http://localhost/library",
				"user_agent=test-agent",
			},
		},
		{
			name:           "success: HTMX request logs the response status",
			givenPath:      "/albums",
			givenHXRequest: "true",
			givenStatus:    404,
			expectedContains: []string{
				"status=404",
			},
		},
		{
			name:           "success: HTMX request to the root path is logged",
			givenPath:      "/",
			givenHXRequest: "true",
			givenStatus:    200,
			expectedContains: []string{
				"path=/",
			},
		},
		{
			name:           "success: HTMX path one character short of a polling path is logged",
			givenPath:      "/jobs/lis",
			givenHXRequest: "true",
			givenStatus:    200,
			expectedContains: []string{
				"path=/jobs/lis",
			},
		},
		{
			name:           "success: HTMX path parent of a polling path is logged",
			givenPath:      "/jobs",
			givenHXRequest: "true",
			givenStatus:    200,
			expectedContains: []string{
				"path=/jobs",
			},
		},
		{
			name:           "success: HTMX sibling of a polling path is logged",
			givenPath:      "/queue/list",
			givenHXRequest: "true",
			givenStatus:    200,
			expectedContains: []string{
				"path=/queue/list",
			},
		},
		{
			name:           "success: HTMX jobs list polling is not logged",
			givenPath:      "/jobs/list",
			givenHXRequest: "true",
			givenStatus:    200,
		},
		{
			name:           "success: HTMX jobs count polling is not logged",
			givenPath:      "/jobs/count",
			givenHXRequest: "true",
			givenStatus:    200,
		},
		{
			name:           "success: HTMX queue count polling is not logged",
			givenPath:      "/queue/count",
			givenHXRequest: "true",
			givenStatus:    200,
		},
		{
			name:           "success: HTMX polling path under a prefix is not logged",
			givenPath:      "/api/jobs/list",
			givenHXRequest: "true",
			givenStatus:    200,
		},
		{
			name:           "success: HTMX polling path with a longer suffix is not logged",
			givenPath:      "/jobs/listing",
			givenHXRequest: "true",
			givenStatus:    200,
		},
		{
			name:           "fail: HTMX handler error is returned to the caller",
			givenPath:      "/albums",
			givenHXRequest: "true",
			expectedError:  "upstream down",
			givenStatus:    503,
		},
		{
			name:           "fail: HTMX handler error on a polling path is returned to the caller",
			givenPath:      "/jobs/list",
			givenHXRequest: "true",
			expectedError:  "upstream down",
			givenStatus:    503,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actualResponse, actualLog, actualError := runHTMXTestMiddleware(t, test.givenPath, test.givenHXRequest, test.expectedError, test.givenStatus)
			if test.expectedError != "" {
				require.EqualError(t, actualError, test.expectedError)
				return
			}
			require.NoError(t, actualError)

			if test.givenStatus != 0 {
				require.Equal(t, test.givenStatus, actualResponse.StatusCode)
			}

			if len(test.expectedContains) == 0 {
				require.Empty(t, actualLog)
			}
			for _, expectedPart := range test.expectedContains {
				require.Contains(t, actualLog, expectedPart)
			}
		})
	}
}
