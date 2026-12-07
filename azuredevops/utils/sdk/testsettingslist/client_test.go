//go:build all || testsettingslist

package testsettingslist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSettingsListTestLocations = `{"count":1,"value":[{"id":"f64d9b94-aad3-4460-89a6-0258726c2b46","area":"TCMServiceMigration","resourceName":"testsettings2","routeTemplate":"{project}/_apis/TCMServiceMigration/{resource}","resourceVersion":1,"minVersion":"4.1","maxVersion":"7.2","releasedVersion":"0.0"}]}`

func testSettingsListTestClient(t *testing.T, status int, reply string, seenPath *string) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(testSettingsListTestLocations))
			return
		}
		if seenPath != nil {
			*seenPath = r.Method + " " + r.URL.Path
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func TestUnitTestSettingsListClient_ReadsTheCollection(t *testing.T) {
	var seen string
	c := testSettingsListTestClient(t, http.StatusOK,
		`{"count":2,"value":[{"testSettingsId":213,"testSettingsName":"Local Test Run","isPublic":true,"machineRoles":"<roles/>"},{"testSettingsId":214,"testSettingsName":"Fabrikam run","areaPath":"Fabrikam"}]}`, &seen)

	got, err := c.ListTestSettings(context.Background(), "Fabrikam")
	require.NoError(t, err)

	require.Len(t, got, 2)
	assert.Equal(t, 213, *got[0].TestSettingsId)
	assert.Equal(t, "Local Test Run", *got[0].TestSettingsName)
	assert.True(t, *got[0].IsPublic)
	assert.Equal(t, "Fabrikam", *got[1].AreaPath)
	assert.True(t, strings.HasPrefix(seen, "GET "), seen)
	assert.True(t, strings.HasSuffix(seen, "/Fabrikam/_apis/TCMServiceMigration/testsettings2"), seen)
}

func TestUnitTestSettingsListClient_EmptyCollection(t *testing.T) {
	c := testSettingsListTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, nil)
	got, err := c.ListTestSettings(context.Background(), "Fabrikam")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestUnitTestSettingsListClient_RejectsAnEmptyProject(t *testing.T) {
	c := testSettingsListTestClient(t, http.StatusOK, `{"value":[]}`, nil)
	_, err := c.ListTestSettings(context.Background(), "")
	require.Error(t, err)
}

func TestUnitTestSettingsListClient_SurfacesAServiceError(t *testing.T) {
	c := testSettingsListTestClient(t, http.StatusNotFound, `{"message":"The project does not exist"}`, nil)
	_, err := c.ListTestSettings(context.Background(), "Fabrikam")
	require.Error(t, err)
}
