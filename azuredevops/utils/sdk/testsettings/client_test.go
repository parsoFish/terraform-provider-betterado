//go:build all || testsettings

package testsettings

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSettingsTestLocations = `{"count":1,"value":[{"id":"8133ce14-962f-42af-a5f9-6aa9defcb9c8","area":"Test","resourceName":"TestSettings","routeTemplate":"{project}/_apis/test/{resource}/{testSettingsId}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`

type testSettingsSeen struct {
	method string
	path   string
	body   string
}

func testSettingsTestClient(t *testing.T, status int, reply string, seen *testSettingsSeen) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(testSettingsTestLocations))
			return
		}
		if seen != nil {
			raw, _ := io.ReadAll(r.Body)
			seen.method, seen.path, seen.body = r.Method, r.URL.Path, string(raw)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func TestUnitTestSettingsClient_CreateSendsTheSettingsAndReadsABareId(t *testing.T) {
	var seen testSettingsSeen
	c := testSettingsTestClient(t, http.StatusOK, `214`, &seen)
	name, content := "Fabrikam run", "<TestSettings/>"

	id, err := c.CreateTestSettings(context.Background(), "Fabrikam", &test.TestSettings{TestSettingsName: &name, TestSettingsContent: &content})
	require.NoError(t, err)

	assert.Equal(t, 214, id)
	assert.Equal(t, http.MethodPost, seen.method)
	assert.True(t, strings.HasSuffix(seen.path, "/Fabrikam/_apis/test/TestSettings"), seen.path)
	assert.JSONEq(t, `{"testSettingsName":"Fabrikam run","testSettingsContent":"<TestSettings/>"}`, seen.body)
}

func TestUnitTestSettingsClient_CreateAcceptsAnObjectCarryingTheId(t *testing.T) {
	c := testSettingsTestClient(t, http.StatusOK, `{"testSettingsId":7}`, nil)
	id, err := c.CreateTestSettings(context.Background(), "Fabrikam", &test.TestSettings{})
	require.NoError(t, err)
	assert.Equal(t, 7, id)
}

func TestUnitTestSettingsClient_CreateRejectsAResponseWithoutAnId(t *testing.T) {
	c := testSettingsTestClient(t, http.StatusOK, `{"other":1}`, nil)
	_, err := c.CreateTestSettings(context.Background(), "Fabrikam", &test.TestSettings{})
	require.Error(t, err)
}

func TestUnitTestSettingsClient_GetReadsTheSettings(t *testing.T) {
	var seen testSettingsSeen
	c := testSettingsTestClient(t, http.StatusOK, `{"testSettingsId":213,"testSettingsName":"Local Test Run","isPublic":true,"machineRoles":"<roles />"}`, &seen)

	got, err := c.GetTestSettingsByID(context.Background(), "Fabrikam", 213)
	require.NoError(t, err)

	assert.True(t, strings.HasSuffix(seen.path, "/Fabrikam/_apis/test/TestSettings/213"), seen.path)
	assert.Equal(t, "Local Test Run", *got.TestSettingsName)
	assert.True(t, *got.IsPublic)
	assert.Equal(t, 213, *got.TestSettingsId)
}

func TestUnitTestSettingsClient_DeleteSendsDelete(t *testing.T) {
	var seen testSettingsSeen
	c := testSettingsTestClient(t, http.StatusNoContent, ``, &seen)
	require.NoError(t, c.DeleteTestSettings(context.Background(), "Fabrikam", 214))
	assert.Equal(t, http.MethodDelete, seen.method)
	assert.True(t, strings.HasSuffix(seen.path, "/Fabrikam/_apis/test/TestSettings/214"), seen.path)
}

func TestUnitTestSettingsClient_ReturnsTheServiceError(t *testing.T) {
	c := testSettingsTestClient(t, http.StatusNotFound, `{"message":"Test settings 9 not found."}`, nil)
	_, err := c.GetTestSettingsByID(context.Background(), "Fabrikam", 9)
	require.Error(t, err)
	require.Error(t, c.DeleteTestSettings(context.Background(), "Fabrikam", 9))
}

func TestUnitTestSettingsClient_RequiresAProjectAndSettings(t *testing.T) {
	c := testSettingsTestClient(t, http.StatusOK, `1`, nil)
	_, err := c.GetTestSettingsByID(context.Background(), "", 1)
	require.Error(t, err)
	_, err = c.CreateTestSettings(context.Background(), "Fabrikam", nil)
	require.Error(t, err)
}
