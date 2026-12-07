//go:build all || releaseworkitems

package releaseworkitems

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	releaseWorkItemsLocationsBody = `{"count":1,"value":[{"id":"4f165cc0-875c-4768-b148-f12f78769fab","area":"Release","resourceName":"workitems","routeTemplate":"{project}/_apis/{area}/releases/{releaseId}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`
	releaseWorkItemsBody          = `{"count":2,"value":[
	  {"id":"12","provider":"TFSGit","state":"Active","title":"first","type":"Bug","url":"https://example.invalid/wi/12"},
	  {"id":"13","title":"second"}
	]}`
)

// releaseWorkItemsTestServer serves the locations document and the work item
// listing, recording the query of the last listing request.
func releaseWorkItemsTestServer(t *testing.T, status int, body string) (Client, *url.Values, *string) {
	t.Helper()
	var gotQuery url.Values
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(releaseWorkItemsLocationsBody))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/workitems"):
			gotQuery = r.URL.Query()
			gotPath = r.URL.Path
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	c := &ClientImpl{Client: *azuredevops.NewAnonymousConnection(srv.URL).GetClientByUrl(srv.URL)}
	return c, &gotQuery, &gotPath
}

func releaseWorkItemsStr(s string) *string { return &s }
func releaseWorkItemsInt(i int) *int       { return &i }

func TestGetReleaseWorkItemsRefs_DecodesAndSendsFilters(t *testing.T) {
	c, _, path := releaseWorkItemsTestServer(t, http.StatusOK, releaseWorkItemsBody)

	got, err := c.GetReleaseWorkItemsRefs(context.Background(), GetReleaseWorkItemsRefsArgs{
		Project:       releaseWorkItemsStr("Contoso Web"),
		ReleaseId:     releaseWorkItemsInt(7),
		BaseReleaseId: releaseWorkItemsInt(5),
		Top:           releaseWorkItemsInt(10),
		ArtifactAlias: releaseWorkItemsStr("_build"),
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "12", *got[0].Id)
	assert.Equal(t, "Bug", *got[0].Type)
	assert.Equal(t, "TFSGit", *got[0].Provider)
	assert.Nil(t, got[1].State)

	decoded, err := url.PathUnescape(*path)
	require.NoError(t, err)
	assert.Contains(t, decoded, "/Contoso Web/_apis/Release/releases/7/workitems")
}

func TestGetReleaseWorkItemsRefs_QueryParameters(t *testing.T) {
	c, query, _ := releaseWorkItemsTestServer(t, http.StatusOK, `{"count":0,"value":[]}`)
	_, err := c.GetReleaseWorkItemsRefs(context.Background(), GetReleaseWorkItemsRefsArgs{
		Project:       releaseWorkItemsStr("proj"),
		ReleaseId:     releaseWorkItemsInt(7),
		BaseReleaseId: releaseWorkItemsInt(5),
		Top:           releaseWorkItemsInt(10),
		ArtifactAlias: releaseWorkItemsStr("_build"),
	})
	require.NoError(t, err)
	assert.Equal(t, "5", query.Get("baseReleaseId"))
	assert.Equal(t, "10", query.Get("$top"))
	assert.Equal(t, "_build", query.Get("artifactAlias"))
}

func TestGetReleaseWorkItemsRefs_OmitsUnsetFilters(t *testing.T) {
	c, query, _ := releaseWorkItemsTestServer(t, http.StatusOK, `{"count":0,"value":[]}`)
	got, err := c.GetReleaseWorkItemsRefs(context.Background(), GetReleaseWorkItemsRefsArgs{
		Project:   releaseWorkItemsStr("proj"),
		ReleaseId: releaseWorkItemsInt(7),
	})
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Empty(t, query.Get("baseReleaseId"))
	assert.Empty(t, query.Get("$top"))
	assert.Empty(t, query.Get("artifactAlias"))
}

func TestGetReleaseWorkItemsRefs_RequiresProjectAndRelease(t *testing.T) {
	c, _, _ := releaseWorkItemsTestServer(t, http.StatusOK, `{"count":0,"value":[]}`)

	_, err := c.GetReleaseWorkItemsRefs(context.Background(), GetReleaseWorkItemsRefsArgs{ReleaseId: releaseWorkItemsInt(7)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Project")

	_, err = c.GetReleaseWorkItemsRefs(context.Background(), GetReleaseWorkItemsRefsArgs{Project: releaseWorkItemsStr("proj")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ReleaseId")
}

func TestGetReleaseWorkItemsRefs_ServerErrorIsReturned(t *testing.T) {
	c, _, _ := releaseWorkItemsTestServer(t, http.StatusNotFound, `{"message":"release 7 does not exist"}`)
	got, err := c.GetReleaseWorkItemsRefs(context.Background(), GetReleaseWorkItemsRefsArgs{
		Project:   releaseWorkItemsStr("proj"),
		ReleaseId: releaseWorkItemsInt(7),
	})
	require.Error(t, err)
	assert.Nil(t, got)
}
