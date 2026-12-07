//go:build all || gitextras

package gitextras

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

const gitextrasLocationsBody = `{"count":1,"value":[{"id":"f1d5d07a-6b89-4384-bef6-446461e31a39","area":"git","resourceName":"limitedRefCriteria","routeTemplate":"{project}/_apis/{area}/repositories/{repositoryId}/{resource}","resourceVersion":1,"minVersion":"2.2","maxVersion":"7.2","releasedVersion":"7.1"}]}`

type gitextrasRecorded struct {
	method string
	path   string
	accept string
	body   string
}

// gitextrasTestClient serves the location document and answers the limitedRefCriteria route
// with the given status and body, recording every non-OPTIONS request.
func gitextrasTestClient(t *testing.T, status int, answer string) (Client, *[]gitextrasRecorded) {
	t.Helper()
	var seen []gitextrasRecorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(gitextrasLocationsBody))
			return
		}
		b, _ := io.ReadAll(r.Body)
		seen = append(seen, gitextrasRecorded{r.Method, r.URL.Path, r.Header.Get("Accept"), string(b)})
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), &seen
}

func gitextrasStr(s string) *string { return &s }

func TestGetLimitedRefCriteria_ReadsBothLists(t *testing.T) {
	c, seen := gitextrasTestClient(t, 200, `{"refExactMatches":["refs/heads/a"],"refNamespaces":["refs/heads/x/"],"url":"u"}`)
	got, err := c.GetLimitedRefCriteria(context.Background(), GetLimitedRefCriteriaArgs{RepositoryID: gitextrasStr("r1")})
	require.NoError(t, err)
	assert.Equal(t, []string{"refs/heads/a"}, got.RefExactMatches)
	assert.Equal(t, []string{"refs/heads/x/"}, got.RefNamespaces)
	require.Len(t, *seen, 1)
	assert.Equal(t, http.MethodGet, (*seen)[0].method)
	assert.True(t, strings.HasSuffix((*seen)[0].path, "/_apis/git/repositories/r1/limitedRefCriteria"), (*seen)[0].path)
	assert.Contains(t, (*seen)[0].accept, "api-version=7.2-preview.1")
}

func TestGetLimitedRefCriteria_ProjectInRoute(t *testing.T) {
	c, seen := gitextrasTestClient(t, 200, `{"refExactMatches":[],"refNamespaces":[]}`)
	_, err := c.GetLimitedRefCriteria(context.Background(), GetLimitedRefCriteriaArgs{Project: gitextrasStr("p1"), RepositoryID: gitextrasStr("r1")})
	require.NoError(t, err)
	assert.Contains(t, (*seen)[0].path, "/p1/_apis/git/repositories/r1/limitedRefCriteria")
}

func TestGetLimitedRefCriteria_RequiresRepository(t *testing.T) {
	c, _ := gitextrasTestClient(t, 200, `{}`)
	_, err := c.GetLimitedRefCriteria(context.Background(), GetLimitedRefCriteriaArgs{})
	require.Error(t, err)
}

func TestGetLimitedRefCriteria_NotFoundKeepsStatus(t *testing.T) {
	c, _ := gitextrasTestClient(t, 404, `{"message":"TF401019: gone","typeKey":"GitRepositoryNotFoundException"}`)
	_, err := c.GetLimitedRefCriteria(context.Background(), GetLimitedRefCriteriaArgs{RepositoryID: gitextrasStr("r1")})
	var wrapped azuredevops.WrappedError
	require.ErrorAs(t, err, &wrapped)
	require.NotNil(t, wrapped.StatusCode)
	assert.Equal(t, 404, *wrapped.StatusCode)
}

func TestSetLimitedRefCriteria_PutsBothListsAndReturnsStored(t *testing.T) {
	c, seen := gitextrasTestClient(t, 200, `{"refExactMatches":["refs/heads/a"],"refNamespaces":["refs/heads/x/"]}`)
	got, err := c.SetLimitedRefCriteria(context.Background(), SetLimitedRefCriteriaArgs{
		RepositoryID: gitextrasStr("r1"),
		Criteria:     &LimitedRefCriteria{RefExactMatches: []string{"refs/heads/a"}},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"refs/heads/x/"}, got.RefNamespaces)
	require.Len(t, *seen, 1)
	assert.Equal(t, http.MethodPut, (*seen)[0].method)
	assert.JSONEq(t, `{"refExactMatches":["refs/heads/a"],"refNamespaces":[]}`, (*seen)[0].body)
}

func TestSetLimitedRefCriteria_RequiresCriteriaAndRepository(t *testing.T) {
	c, seen := gitextrasTestClient(t, 200, `{}`)
	_, err := c.SetLimitedRefCriteria(context.Background(), SetLimitedRefCriteriaArgs{RepositoryID: gitextrasStr("r1")})
	require.Error(t, err)
	_, err = c.SetLimitedRefCriteria(context.Background(), SetLimitedRefCriteriaArgs{Criteria: &LimitedRefCriteria{}})
	require.Error(t, err)
	assert.Empty(t, *seen)
}
