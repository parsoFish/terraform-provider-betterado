//go:build all || testlookups

package testlookups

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

const testLookupsTestLocations = `{"count":2,"value":[` +
	`{"id":"f9ceee62-c8be-4c16-84f2-710929df32d2","area":"TCMServiceMigration","resourceName":"testfailuretype","routeTemplate":"{project}/_apis/TCMServiceMigration/{resource}","resourceVersion":1,"minVersion":"4.1","maxVersion":"7.2","releasedVersion":"0.0"},` +
	`{"id":"d1d88a69-25f9-4a42-a537-c605e0077ce8","area":"TCMServiceMigration","resourceName":"testresolutionstate","routeTemplate":"{project}/_apis/TCMServiceMigration/{resource}","resourceVersion":1,"minVersion":"4.1","maxVersion":"7.2","releasedVersion":"0.0"}]}`

func testLookupsTestClient(t *testing.T, status int, reply string, path *string) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(testLookupsTestLocations))
			return
		}
		if path != nil {
			*path = r.Method + " " + r.URL.Path
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func TestUnitTestLookupsClient_GetFailureTypes(t *testing.T) {
	var path string
	c := testLookupsTestClient(t, http.StatusOK, `{"count":2,"value":[{"id":0,"name":"None"},{"id":1,"name":"Regression"}]}`, &path)

	got, err := c.GetFailureTypes(context.Background(), "Fabrikam")
	require.NoError(t, err)

	require.Len(t, got, 2)
	assert.Equal(t, 1, *got[1].Id)
	assert.Equal(t, "Regression", *got[1].Name)
	assert.True(t, strings.HasPrefix(path, "GET "), path)
	assert.True(t, strings.HasSuffix(path, "/Fabrikam/_apis/TCMServiceMigration/testfailuretype"), path)
}

func TestUnitTestLookupsClient_GetResolutionStates(t *testing.T) {
	var path string
	c := testLookupsTestClient(t, http.StatusOK, `{"count":1,"value":[{"id":852,"name":"Configuration issue"}]}`, &path)

	got, err := c.GetResolutionStates(context.Background(), "Fabrikam")
	require.NoError(t, err)

	require.Len(t, got, 1)
	assert.Equal(t, 852, *got[0].Id)
	assert.Equal(t, "Configuration issue", *got[0].Name)
	assert.True(t, strings.HasSuffix(path, "/Fabrikam/_apis/TCMServiceMigration/testresolutionstate"), path)
}

func TestUnitTestLookupsClient_EmptyListIsNotAnError(t *testing.T) {
	c := testLookupsTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, nil)
	got, err := c.GetFailureTypes(context.Background(), "Fabrikam")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestUnitTestLookupsClient_RejectsAnEmptyProject(t *testing.T) {
	c := testLookupsTestClient(t, http.StatusOK, `{"value":[]}`, nil)
	_, err := c.GetFailureTypes(context.Background(), "")
	require.Error(t, err)
	_, err = c.GetResolutionStates(context.Background(), "")
	require.Error(t, err)
}

func TestUnitTestLookupsClient_ServerErrorIsReturned(t *testing.T) {
	c := testLookupsTestClient(t, http.StatusInternalServerError, `{"message":"boom"}`, nil)
	_, err := c.GetResolutionStates(context.Background(), "Fabrikam")
	require.Error(t, err)
}
