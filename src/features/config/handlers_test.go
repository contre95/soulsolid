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

// The settings form takes exclude patterns separated by commas, and refuses
// the whole form when one is malformed.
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
			name:           "success: field with only separators clears the patterns",
			givenExclude:   " , ,",
			expectedStatus: http.StatusOK,
		},
		{
			name:            "success: single pattern is saved",
			givenExclude:    "*.mp3",
			expectedExclude: []string{"*.mp3"},
			expectedStatus:  http.StatusOK,
		},
		{
			name:            "success: spaces and empty entries are dropped",
			givenExclude:    " *.mp3 ,, *sample* ,",
			expectedExclude: []string{"*.mp3", "*sample*"},
			expectedStatus:  http.StatusOK,
		},
		{
			name:            "fail: malformed pattern keeps the saved ones",
			givenExclude:    "*.mp3, [a",
			expectedError:   `Invalid exclude pattern "[a"`,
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
