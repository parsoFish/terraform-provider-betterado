//go:build all || data_test_suites_recycle_bin

package testrecyclebin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recycleBinRecorded struct {
	paths   []string
	queries []string
	accept  string
}

// newRecycleBinTestClient answers every request in order from the replies list,
// each carrying the continuation token of the same index (empty = last page).
func newRecycleBinTestClient(t *testing.T, replies []string, tokens []string) (Client, *recycleBinRecorded) {
	t.Helper()
	rec := &recycleBinRecorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := len(rec.paths)
		rec.paths = append(rec.paths, r.URL.Path)
		rec.queries = append(rec.queries, r.URL.RawQuery)
		rec.accept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", "application/json")
		if i < len(tokens) && tokens[i] != "" {
			w.Header().Set(azuredevops.HeaderKeyContinuationToken, tokens[i])
		}
		_, _ = w.Write([]byte(replies[i]))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), rec
}

func TestUnitTestRecycleBinClient_ListAllFollowsContinuation(t *testing.T) {
	c, rec := newRecycleBinTestClient(t, []string{
		`{"count":1,"value":[{"id":11,"name":"first","plan":{"id":3,"name":"P"}}]}`,
		`{"count":1,"value":[{"id":12,"name":"second"}]}`,
	}, []string{"2026-12-01T00:00:00Z", ""})

	suites, err := c.ListDeletedTestSuites(context.Background(), ListArgs{Project: "proj"})
	require.NoError(t, err)
	require.Len(t, suites, 2)
	assert.Equal(t, 11, *suites[0].Id)
	assert.Equal(t, "P", *suites[0].Plan.Name)
	assert.Equal(t, 12, *suites[1].Id)

	assert.Equal(t, []string{"/proj/_apis/testplan/recycleBin/TestSuite", "/proj/_apis/testplan/recycleBin/TestSuite"}, rec.paths)
	assert.Equal(t, "", rec.queries[0])
	assert.Equal(t, "continuationToken=2026-12-01T00%3A00%3A00Z", rec.queries[1])
	assert.Contains(t, rec.accept, "api-version=7.2-preview.1")
}

func TestUnitTestRecycleBinClient_PlanAndSuiteRoutes(t *testing.T) {
	plan, suite := 7, 9
	c, rec := newRecycleBinTestClient(t, []string{`{"count":0,"value":[]}`, `{"id":9,"name":"only"}`}, nil)

	suites, err := c.ListDeletedTestSuites(context.Background(), ListArgs{Project: "proj", PlanID: &plan})
	require.NoError(t, err)
	assert.Empty(t, suites)

	suites, err = c.ListDeletedTestSuites(context.Background(), ListArgs{Project: "proj", PlanID: &plan, SuiteID: &suite})
	require.NoError(t, err)
	require.Len(t, suites, 1, "a body that is one suite object is returned as a one-element list")
	assert.Equal(t, 9, *suites[0].Id)

	assert.Equal(t, []string{
		"/proj/_apis/testplan/recycleBin/TestPlan/7/TestSuite",
		"/proj/_apis/testplan/recycleBin/TestPlan/7/TestSuite/9",
	}, rec.paths)
}

func TestUnitTestRecycleBinClient_RejectsBadArguments(t *testing.T) {
	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection("http://127.0.0.1:1"))
	suite := 4

	_, err := c.ListDeletedTestSuites(context.Background(), ListArgs{})
	require.Error(t, err, "an empty project is refused before any request")

	_, err = c.ListDeletedTestSuites(context.Background(), ListArgs{Project: "proj", SuiteID: &suite})
	require.Error(t, err, "a suite id without a plan id is refused before any request")
}

func TestUnitTestRecycleBinClient_ServerErrorIsReturned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"Test plan 1 not found.","typeKey":"TestObjectNotFoundException"}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
	plan := 1

	_, err := c.ListDeletedTestSuites(context.Background(), ListArgs{Project: "proj", PlanID: &plan})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Test plan 1 not found")
}

func TestUnitTestRecycleBinClient_RunawayContinuationIsBounded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(azuredevops.HeaderKeyContinuationToken, "again")
		_, _ = w.Write([]byte(`{"count":0,"value":[]}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))

	_, err := c.ListDeletedTestSuites(context.Background(), ListArgs{Project: "proj"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "continuation tokens")
}
