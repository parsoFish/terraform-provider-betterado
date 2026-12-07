//go:build all || release

package releaseruntimereads

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const releaseRuntimeReadsTestLocations = `{"count":3,"value":[
{"id":"23f461c8-629a-4144-a076-3054fa5f268a","area":"Release","resourceName":"history","routeTemplate":"{project}/_apis/Release/releases/{releaseId}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"cd42261a-f5c6-41c8-9259-f078989b9f25","area":"Release","resourceName":"issues","routeTemplate":"{project}/_apis/{area}/{resource}/{buildId}","resourceVersion":1,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"c5b602b6-d1b3-4363-8a51-94384f78068f","area":"Release","resourceName":"tags","routeTemplate":"{project}/_apis/{area}/releases/{releaseId}/{resource}/{*tag}","resourceVersion":1,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"7.1"}]}`

type releaseRuntimeReadsRecorded struct {
	method, path, query string
}

// releaseRuntimeReadsTestClient serves the location document and answers every
// other request with the given status and body, recording the last request.
func releaseRuntimeReadsTestClient(t *testing.T, status int, reply string) (Client, *releaseRuntimeReadsRecorded) {
	t.Helper()
	last := &releaseRuntimeReadsRecorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(releaseRuntimeReadsTestLocations))
			return
		}
		*last = releaseRuntimeReadsRecorded{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return &ClientImpl{Client: *azuredevops.NewAnonymousConnection(srv.URL).GetClientByUrl(srv.URL)}, last
}

func TestReleaseRuntimeReadsClient_GetReleaseHistory(t *testing.T) {
	c, last := releaseRuntimeReadsTestClient(t, http.StatusOK,
		`{"count":1,"value":[{"comment":"created","changeType":"Add","changeDetails":"details","releaseId":7,"definitionSnapshotRevision":2,"changedBy":{"displayName":"Ada"}}]}`)
	project, id := "proj", 7

	got, err := c.GetReleaseHistory(context.Background(), GetReleaseHistoryArgs{Project: &project, ReleaseId: &id})
	require.NoError(t, err)
	require.Len(t, *got, 1)
	assert.Equal(t, "Add", *(*got)[0].ChangeType)
	assert.Equal(t, "Ada", *(*got)[0].ChangedBy.DisplayName)
	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/proj/_apis/Release/releases/7/history", last.path)
}

func TestReleaseRuntimeReadsClient_GetBuildIssues(t *testing.T) {
	c, last := releaseRuntimeReadsTestClient(t, http.StatusOK,
		`{"count":1,"value":[{"issueType":"warning","message":"trigger skipped","data":{"k":"v"}}]}`)
	project, build := "proj", 175

	got, err := c.GetBuildIssues(context.Background(), GetBuildIssuesArgs{Project: &project, BuildId: &build})
	require.NoError(t, err)
	require.Len(t, *got, 1)
	assert.Equal(t, "warning", *(*got)[0].IssueType)
	assert.Equal(t, "v", (*(*got)[0].Data)["k"])
	assert.Equal(t, "/proj/_apis/Release/issues/175", last.path)
}

func TestReleaseRuntimeReadsClient_GetReleaseTags(t *testing.T) {
	c, last := releaseRuntimeReadsTestClient(t, http.StatusOK, `{"count":2,"value":["alpha","beta"]}`)
	project, id := "proj", 7

	got, err := c.GetReleaseTags(context.Background(), GetReleaseTagsArgs{Project: &project, ReleaseId: &id})
	require.NoError(t, err)
	assert.Equal(t, []string{"alpha", "beta"}, *got)
	assert.Equal(t, "/proj/_apis/Release/releases/7/tags", last.path)
}

func TestReleaseRuntimeReadsClient_RejectsMissingArguments(t *testing.T) {
	c, last := releaseRuntimeReadsTestClient(t, http.StatusOK, `{"count":0,"value":[]}`)
	project, id, empty := "proj", 7, ""

	_, err := c.GetReleaseHistory(context.Background(), GetReleaseHistoryArgs{ReleaseId: &id})
	require.Error(t, err)
	_, err = c.GetReleaseHistory(context.Background(), GetReleaseHistoryArgs{Project: &project})
	require.Error(t, err)
	_, err = c.GetReleaseTags(context.Background(), GetReleaseTagsArgs{Project: &empty, ReleaseId: &id})
	require.Error(t, err)
	_, err = c.GetBuildIssues(context.Background(), GetBuildIssuesArgs{Project: &project})
	require.Error(t, err)
	assert.Empty(t, last.method, "no request is sent for a rejected argument")
}

func TestReleaseRuntimeReadsClient_ReturnsServerError(t *testing.T) {
	c, _ := releaseRuntimeReadsTestClient(t, http.StatusNotFound, `{"message":"VS402869: release not found"}`)
	project, id := "proj", 7

	_, err := c.GetReleaseTags(context.Background(), GetReleaseTagsArgs{Project: &project, ReleaseId: &id})
	require.Error(t, err)
}
