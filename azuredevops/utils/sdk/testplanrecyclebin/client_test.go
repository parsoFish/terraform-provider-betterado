//go:build all || testplanrecyclebin

package testplanrecyclebin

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

const testPlanRecycleBinTestLocations = `{"count":1,"value":[{"id":"04c64b80-239e-426c-b79d-b1ca8951ce26","area":"testplan","resourceName":"TestPlan","routeTemplate":"{project}/_apis/{area}/recycleBin/{resource}/{planId}","resourceVersion":1,"minVersion":"7.2","maxVersion":"7.2","releasedVersion":"0.0"}]}`

type testPlanRecycleBinSeen struct {
	path   string
	query  string
	accept string
}

func testPlanRecycleBinTestClient(t *testing.T, status int, reply string, header map[string]string, seen *testPlanRecycleBinSeen) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(testPlanRecycleBinTestLocations))
			return
		}
		if seen != nil {
			seen.path, seen.query, seen.accept = r.URL.Path, r.URL.RawQuery, r.Header.Get("Accept")
		}
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func TestUnitTestPlanRecycleBinClient_ListReadsPlansAndTheContinuationToken(t *testing.T) {
	var seen testPlanRecycleBinSeen
	c := testPlanRecycleBinTestClient(t, http.StatusOK,
		`{"count":1,"value":[{"id":41,"name":"Release 9 plan","state":"Active"}]}`,
		map[string]string{azuredevops.HeaderKeyContinuationToken: "next-page"}, &seen)

	page, err := c.ListDeletedTestPlans(context.Background(), "Fabrikam", "")
	require.NoError(t, err)

	require.Len(t, page.Plans, 1)
	assert.Equal(t, 41, *page.Plans[0].Id)
	assert.Equal(t, "Release 9 plan", *page.Plans[0].Name)
	assert.Equal(t, "next-page", page.ContinuationToken)
	assert.True(t, strings.HasSuffix(seen.path, "/Fabrikam/_apis/testplan/recycleBin/TestPlan"), seen.path)
	assert.Contains(t, seen.accept, "api-version=7.2-preview.1")
	assert.NotContains(t, seen.query, "continuationToken")
}

func TestUnitTestPlanRecycleBinClient_ListSendsTheContinuationToken(t *testing.T) {
	var seen testPlanRecycleBinSeen
	c := testPlanRecycleBinTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, nil, &seen)

	page, err := c.ListDeletedTestPlans(context.Background(), "Fabrikam", "tok 1")
	require.NoError(t, err)

	assert.Empty(t, page.Plans)
	assert.Empty(t, page.ContinuationToken)
	assert.Contains(t, seen.query, "continuationToken=tok+1")
}

func TestUnitTestPlanRecycleBinClient_RejectsAnEmptyProject(t *testing.T) {
	c := testPlanRecycleBinTestClient(t, http.StatusOK, `{"value":[]}`, nil, nil)
	_, err := c.ListDeletedTestPlans(context.Background(), "", "")
	require.Error(t, err)
}

func TestUnitTestPlanRecycleBinClient_ServerErrorIsReturned(t *testing.T) {
	c := testPlanRecycleBinTestClient(t, http.StatusNotFound, `{"message":"not served"}`, nil, nil)
	_, err := c.ListDeletedTestPlans(context.Background(), "Fabrikam", "")
	require.Error(t, err)
}
