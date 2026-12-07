//go:build all || testflakysettings

package testflakysettings

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testFlakySettingsLocations = `{"count":1,"value":[{"id":"7319952e-e5a9-4e19-a006-84f3be8b7c68","area":"testresults","resourceName":"settings","routeTemplate":"{project}/_apis/testresults/{resource}","resourceVersion":3,"minVersion":"5.1","maxVersion":"7.2","releasedVersion":"0.0"}]}`

const testFlakySettingsBody = `{"flakySettings":{"flakyDetection":{"flakyDetectionType":"system","flakyDetectionPipelines":{"isAllPipelinesAllowed":true}},"flakyInSummaryReport":true,"manualMarkUnmarkFlaky":false,"isFlakyBugCreated":null,"advancedSystemDetectionMode":"disabled"}}`

type testFlakySettingsSeen struct {
	method string
	path   string
	accept string
	body   string
}

// testFlakySettingsClientForURL talks to a fixed base URL (a test server).
func testFlakySettingsClientForURL(connection *azuredevops.Connection, baseURL string) Client {
	return &ClientImpl{resolve: func(context.Context) (*azuredevops.Client, error) {
		return connection.GetClientByUrl(baseURL), nil
	}}
}

func testFlakySettingsClient(t *testing.T, status int, reply string, seen *testFlakySettingsSeen) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(testFlakySettingsLocations))
			return
		}
		if seen != nil {
			raw, _ := io.ReadAll(r.Body)
			seen.method, seen.path, seen.accept, seen.body = r.Method, r.URL.Path, r.Header.Get("Accept"), string(raw)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return testFlakySettingsClientForURL(azuredevops.NewAnonymousConnection(srv.URL), srv.URL)
}

func TestUnitTestFlakySettingsClient_GetReadsTheFlakySettings(t *testing.T) {
	var seen testFlakySettingsSeen
	c := testFlakySettingsClient(t, http.StatusOK, testFlakySettingsBody, &seen)

	got, err := c.GetFlakySettings(context.Background(), "Fabrikam")
	require.NoError(t, err)

	assert.Equal(t, http.MethodGet, seen.method)
	assert.True(t, strings.HasSuffix(seen.path, "/Fabrikam/_apis/testresults/settings"), seen.path)
	assert.Contains(t, seen.accept, "api-version=7.1-preview.3")
	require.NotNil(t, got.FlakyDetection)
	assert.Equal(t, FlakyDetectionTypeSystem, *got.FlakyDetection.FlakyDetectionType)
	assert.True(t, *got.FlakyDetection.FlakyDetectionPipelines.IsAllPipelinesAllowed)
	assert.True(t, *got.FlakyInSummaryReport)
	assert.False(t, *got.ManualMarkUnmarkFlaky)
	assert.Nil(t, got.IsFlakyBugCreated)
	assert.Equal(t, "disabled", *got.AdvancedSystemDetectionMode)
}

func TestUnitTestFlakySettingsClient_UpdatePatchesTheWrappedSettings(t *testing.T) {
	var seen testFlakySettingsSeen
	c := testFlakySettingsClient(t, http.StatusOK, testFlakySettingsBody, &seen)
	yes := true

	got, err := c.UpdateFlakySettings(context.Background(), "Fabrikam", &FlakySettings{ManualMarkUnmarkFlaky: &yes})
	require.NoError(t, err)

	assert.Equal(t, http.MethodPatch, seen.method)
	assert.JSONEq(t, `{"flakySettings":{"manualMarkUnmarkFlaky":true}}`, seen.body)
	assert.NotNil(t, got)
}

func TestUnitTestFlakySettingsClient_GetRejectsABodyWithoutFlakySettings(t *testing.T) {
	c := testFlakySettingsClient(t, http.StatusOK, `{}`, nil)
	_, err := c.GetFlakySettings(context.Background(), "Fabrikam")
	require.Error(t, err)
}

func TestUnitTestFlakySettingsClient_ReturnsTheServiceError(t *testing.T) {
	c := testFlakySettingsClient(t, http.StatusNotFound, `{"message":"project not found"}`, nil)
	_, err := c.GetFlakySettings(context.Background(), "Fabrikam")
	require.Error(t, err)
}

func TestUnitTestFlakySettingsClient_RequiresAProject(t *testing.T) {
	c := testFlakySettingsClient(t, http.StatusOK, testFlakySettingsBody, nil)
	_, err := c.GetFlakySettings(context.Background(), "")
	require.Error(t, err)
	_, err = c.UpdateFlakySettings(context.Background(), "Fabrikam", nil)
	require.Error(t, err)
}
