//go:build all || taskagentlibrary

package taskagentlibrary

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const taskAgentLibraryLocationsBody = `{"count":4,"value":[
 {"id":"adcfd8bc-b184-43ba-bd84-7c8c6a2ff421","area":"distributedtask","resourceName":"securefiles","routeTemplate":"{project}/_apis/{area}/{resource}/{secureFileId}","resourceVersion":1,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"7.1"},
 {"id":"60aac929-f0cd-4bc8-9ce4-6b30e8f1b1bd","area":"distributedtask","resourceName":"tasks","routeTemplate":"_apis/{area}/{resource}/{taskId}/{versionString}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
 {"id":"100cc92a-b255-47fa-9ab3-e44a2985a3ac","area":"distributedtask","resourceName":"revisions","routeTemplate":"{project}/_apis/{area}/taskgroups/{taskGroupId}/{resource}","resourceVersion":1,"minVersion":"3.1","maxVersion":"7.2","releasedVersion":"0.0"},
 {"id":"f5b09dd5-9d54-45a1-8b5a-1c8287d634cc","area":"distributedtask","resourceName":"variablegroups","routeTemplate":"{project}/_apis/{area}/{resource}/{groupId}","resourceVersion":2,"minVersion":"3.1","maxVersion":"7.2","releasedVersion":"7.1"}
]}`

// taskAgentLibraryServer serves the location document and delegates every other request to handler.
func taskAgentLibraryServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(taskAgentLibraryLocationsBody))
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func TestListSecureFiles_neverAsksForDownloadTickets(t *testing.T) {
	var query string
	c := taskAgentLibraryServer(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		assert.Contains(t, r.URL.Path, "/proj/_apis/distributedtask/securefiles")
		_, _ = w.Write([]byte(`{"count":1,"value":[{"id":"11111111-1111-1111-1111-111111111111","name":"cert.pfx","properties":{"k":"v"}}]}`))
	})
	project := "proj"
	filter := taskagent.SecureFileActionFilterValues.Use
	files, err := c.ListSecureFiles(context.Background(), &ListSecureFilesArgs{Project: &project, ActionFilter: &filter})
	require.NoError(t, err)
	require.Len(t, *files, 1)
	assert.Equal(t, "cert.pfx", *(*files)[0].Name)
	assert.Contains(t, query, "includeDownloadTickets=false")
	assert.Contains(t, query, "actionFilter=use")
}

func TestListSecureFiles_rejectsMissingProject(t *testing.T) {
	c := taskAgentLibraryServer(t, func(http.ResponseWriter, *http.Request) {})
	_, err := c.ListSecureFiles(context.Background(), &ListSecureFilesArgs{})
	require.Error(t, err)
	_, err = c.ListSecureFiles(context.Background(), nil)
	require.Error(t, err)
}

func TestListTaskDefinitions_sendsOneVisibilityParameterPerHub(t *testing.T) {
	var query string
	c := taskAgentLibraryServer(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"count":2,"value":[{"id":"22222222-2222-2222-2222-222222222222","name":"Bash","version":{"major":3,"minor":1,"patch":0}},{"id":"33333333-3333-3333-3333-333333333333","name":"CmdLine"}]}`))
	})
	scope := false
	defs, err := c.ListTaskDefinitions(context.Background(), &ListTaskDefinitionsArgs{Visibility: &[]string{"Build", "Release"}, ScopeLocal: &scope})
	require.NoError(t, err)
	require.Len(t, *defs, 2)
	assert.Equal(t, 3, *(*defs)[0].Version.Major)
	assert.Contains(t, query, "visibility=Build&visibility=Release", "a comma-joined value would match no hub")
	assert.Contains(t, query, "scopeLocal=false")
}

func TestListTaskGroupRevisions_readsHistory(t *testing.T) {
	id := uuid.New()
	c := taskAgentLibraryServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Contains(t, r.URL.Path, "/proj/_apis/distributedtask/taskgroups/"+id.String()+"/revisions")
		assert.Contains(t, r.Header.Get("Accept"), "api-version=7.1-preview")
		_, _ = w.Write([]byte(`{"count":2,"value":[
		 {"taskGroupId":"` + id.String() + `","revision":2,"majorVersion":1,"changeType":"update","changedDate":"2026-12-04T14:48:00.583Z","comment":"second","fileId":9,"changedBy":{"displayName":"Ann"}},
		 {"taskGroupId":"` + id.String() + `","revision":1,"majorVersion":1,"changeType":"add","comment":null}]}`))
	})
	project := "proj"
	revisions, err := c.ListTaskGroupRevisions(context.Background(), &ListTaskGroupRevisionsArgs{Project: &project, TaskGroupID: &id})
	require.NoError(t, err)
	require.Len(t, *revisions, 2)
	assert.Equal(t, 2, *(*revisions)[0].Revision)
	assert.Equal(t, taskagent.AuditActionValues.Update, *(*revisions)[0].ChangeType)
	assert.Equal(t, "Ann", *(*revisions)[0].ChangedBy.DisplayName)

	_, err = c.ListTaskGroupRevisions(context.Background(), &ListTaskGroupRevisionsArgs{Project: &project})
	require.Error(t, err, "a task group id is required")
}

func TestListVariableGroups_followsTheContinuationToken(t *testing.T) {
	var mu sync.Mutex
	var tokens []string
	c := taskAgentLibraryServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		token := r.URL.Query().Get("continuationToken")
		tokens = append(tokens, token)
		assert.Equal(t, "2", r.URL.Query().Get("$top"))
		switch token {
		case "":
			w.Header().Set("x-ms-continuationtoken", "8")
			_, _ = w.Write([]byte(`{"count":2,"value":[{"id":10,"name":"a"},{"id":9,"name":"b"}]}`))
		case "8":
			w.Header().Set("x-ms-continuationtoken", "6")
			_, _ = w.Write([]byte(`{"count":2,"value":[{"id":8,"name":"c"},{"id":7,"name":"d"}]}`))
		default:
			_, _ = w.Write([]byte(`{"count":1,"value":[{"id":6,"name":"e"}]}`))
		}
	})
	project, size := "proj", 2
	groups, err := c.ListVariableGroups(context.Background(), &ListVariableGroupsArgs{Project: &project, PageSize: &size})
	require.NoError(t, err)
	var names []string
	for _, g := range *groups {
		names = append(names, *g.Name)
	}
	assert.Equal(t, []string{"a", "b", "c", "d", "e"}, names)
	assert.Equal(t, []string{"", "8", "6"}, tokens)
}

func TestListVariableGroups_stopsWhenTheServiceRepeatsAPage(t *testing.T) {
	calls := 0
	c := taskAgentLibraryServer(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("x-ms-continuationtoken", "5")
		_, _ = w.Write([]byte(`{"count":1,"value":[{"id":5,"name":"only"}]}`))
	})
	project := "proj"
	groups, err := c.ListVariableGroups(context.Background(), &ListVariableGroupsArgs{Project: &project})
	require.NoError(t, err)
	assert.Len(t, *groups, 1)
	assert.LessOrEqual(t, calls, 3, "a repeated page must end the listing")
}

func TestListVariableGroups_passesFilters(t *testing.T) {
	var query string
	c := taskAgentLibraryServer(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"count":0,"value":[]}`))
	})
	project, name := "proj", "grp*"
	action, order := taskagent.VariableGroupActionFilterValues.Manage, taskagent.VariableGroupQueryOrderValues.IdAscending
	groups, err := c.ListVariableGroups(context.Background(), &ListVariableGroupsArgs{Project: &project, GroupName: &name, ActionFilter: &action, QueryOrder: &order})
	require.NoError(t, err)
	assert.Empty(t, *groups)
	for _, want := range []string{"groupName=grp%2A", "actionFilter=manage", "queryOrder=idAscending"} {
		assert.True(t, strings.Contains(query, want), "query %q lacks %q", query, want)
	}
}

func TestListVariableGroups_surfacesAServiceError(t *testing.T) {
	c := taskAgentLibraryServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"denied"}`))
	})
	project := "proj"
	_, err := c.ListVariableGroups(context.Background(), &ListVariableGroupsArgs{Project: &project})
	require.Error(t, err)
}
