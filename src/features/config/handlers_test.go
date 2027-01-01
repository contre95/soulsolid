package config

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

// submitExclude submits the settings form with givenExclude in its exclude
// field, over a config that already excludes "saved*". It returns the response
// status, the error message the response carries, and the patterns configured
// afterwards.
func submitExclude(t *testing.T, givenExclude string) (int, string, []string) {
	t.Helper()

	manager := &Manager{
		config:     &Config{Import: Import{Exclude: []string{"saved*"}}},
		configPath: filepath.Join(t.TempDir(), "config.yaml"),
	}
	app := fiber.New()
	app.Post("/settings", NewHandler(manager).UpdateSettings)

	form := url.Values{"import.duplicates": {"queue"}, "import.exclude": {givenExclude}}
	request := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", fiber.MIMEApplicationForm)

	response, err := app.Test(request)
	require.NoError(t, err)
	defer response.Body.Close()

	var body struct{ Error string }
	require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
	return response.StatusCode, body.Error, manager.Get().Import.Exclude
}

// The settings form takes one exclude pattern per line, and refuses the whole
// form when one is malformed.
func TestUpdateSettings_Exclude(t *testing.T) {
	tests := []struct {
		name            string
		givenExclude    string
		expectedError   string
		expectedExclude []string
		expectedStatus  int
	}{
		{
			name:           "success: empty field clears the patterns",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "success: field with only blank lines clears the patterns",
			givenExclude:   " \r\n\r\n",
			expectedStatus: http.StatusOK,
		},
		{
			name:            "success: single pattern is saved",
			givenExclude:    "*.mp3",
			expectedExclude: []string{"*.mp3"},
			expectedStatus:  http.StatusOK,
		},
		{
			name:            "success: surrounding spaces and blank lines are dropped",
			givenExclude:    " *.mp3 \r\n\r\n *sample* \r\n",
			expectedExclude: []string{"*.mp3", "*sample*"},
			expectedStatus:  http.StatusOK,
		},
		{
			name:            "success: pattern containing a comma is kept whole",
			givenExclude:    "*live, demo*\r\n*.mp3",
			expectedExclude: []string{"*live, demo*", "*.mp3"},
			expectedStatus:  http.StatusOK,
		},
		{
			name:            "fail: malformed pattern keeps the saved ones",
			givenExclude:    "*.mp3\r\n[a",
			expectedError:   `Invalid exclude pattern "[a"`,
			expectedExclude: []string{"saved*"},
			expectedStatus:  http.StatusBadRequest,
		},
		{
			name:            "fail: pattern malformed only at its end keeps the saved ones",
			givenExclude:    "sample*[",
			expectedError:   `Invalid exclude pattern "sample*["`,
			expectedExclude: []string{"saved*"},
			expectedStatus:  http.StatusBadRequest,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actualStatus, actualError, actualExclude := submitExclude(t, test.givenExclude)
			require.Equal(t, test.expectedStatus, actualStatus)
			require.Equal(t, test.expectedError, actualError)
			require.Equal(t, test.expectedExclude, actualExclude)
		})
	}
}
