//go:build all || projectproperties

package projectproperties

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	projectsPropertiesTestA         = "11111111-1111-1111-1111-111111111111"
	projectsPropertiesTestB         = "22222222-2222-2222-2222-222222222222"
	projectsPropertiesLocationsBody = `{"count":1,"value":[{"id":"0a3ffdfc-fe94-47a6-bb27-79bf3f762eac","area":"core","resourceName":"projectsproperties","routeTemplate":"_apis/{resource}","resourceVersion":1,"minVersion":"5.1","maxVersion":"7.2","releasedVersion":"0.0"}]}`
)

type projectsPropertiesSeen struct {
	query  url.Values
	accept string
}

// projectsPropertiesTestClient serves the resource-location document plus a fixed
// properties body, recording the last properties request.
func projectsPropertiesTestClient(t *testing.T, status int, body string, seen *projectsPropertiesSeen) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(projectsPropertiesLocationsBody))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/_apis/projectsproperties"):
			if seen != nil {
				seen.query = r.URL.Query()
				seen.accept = r.Header.Get("Accept")
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func TestGetProjectsProperties_SendsIdsFilterAndPreviewVersion(t *testing.T) {
	var seen projectsPropertiesSeen
	body := `{"count":2,"value":[
	  {"projectId":"` + projectsPropertiesTestA + `","properties":[{"name":"System.Foo","value":"1"},{"name":"Team.Bar","value":"two"}]},
	  {"projectId":"` + projectsPropertiesTestB + `","properties":[]}
	]}`
	c := projectsPropertiesTestClient(t, http.StatusOK, body, &seen)

	idA, idB := uuid.MustParse(projectsPropertiesTestA), uuid.MustParse(projectsPropertiesTestB)
	got, err := c.GetProjectsProperties(context.Background(), &GetProjectsPropertiesArgs{
		ProjectIds: &[]uuid.UUID{idA, idB},
		Properties: &[]string{"System.*", "Team.Bar"},
	})
	require.NoError(t, err)

	assert.Equal(t, projectsPropertiesTestA+","+projectsPropertiesTestB, seen.query.Get("projectIds"))
	assert.Equal(t, "System.*,Team.Bar", seen.query.Get("properties"))
	assert.Contains(t, seen.accept, "api-version=7.1-preview.1")

	require.Len(t, *got, 2)
	first := (*got)[0]
	assert.Equal(t, idA, *first.ProjectId)
	require.Len(t, *first.Properties, 2)
	assert.Equal(t, "System.Foo", *(*first.Properties)[0].Name)
	assert.Equal(t, "1", (*first.Properties)[0].Value)
	assert.Empty(t, *(*got)[1].Properties)
}

func TestGetProjectsProperties_OmitsAnEmptyFilter(t *testing.T) {
	var seen projectsPropertiesSeen
	c := projectsPropertiesTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, &seen)
	id := uuid.MustParse(projectsPropertiesTestA)

	_, err := c.GetProjectsProperties(context.Background(), &GetProjectsPropertiesArgs{ProjectIds: &[]uuid.UUID{id}, Properties: &[]string{}})
	require.NoError(t, err)
	assert.False(t, seen.query.Has("properties"))
}

func TestGetProjectsProperties_RejectsMissingArguments(t *testing.T) {
	c := projectsPropertiesTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, nil)
	for name, args := range map[string]*GetProjectsPropertiesArgs{
		"nil args":  nil,
		"nil ids":   {},
		"empty ids": {ProjectIds: &[]uuid.UUID{}},
	} {
		_, err := c.GetProjectsProperties(context.Background(), args)
		require.Error(t, err, name)
	}
}

func TestGetProjectsProperties_ReturnsTheServiceError(t *testing.T) {
	c := projectsPropertiesTestClient(t, http.StatusNotFound, `{"message":"VS800075: The project does not exist","typeKey":"ProjectDoesNotExistException"}`, nil)
	id := uuid.MustParse(projectsPropertiesTestA)

	_, err := c.GetProjectsProperties(context.Background(), &GetProjectsPropertiesArgs{ProjectIds: &[]uuid.UUID{id}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "VS800075")
}
