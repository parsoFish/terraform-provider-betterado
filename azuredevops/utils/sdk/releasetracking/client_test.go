//go:build all || releasetracking

package releasetracking

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const releaseTrackingLocationsBody = `{"count":6,"value":[
{"id":"0e5def23-78b3-461f-8198-1558f25041c8","area":"Release","resourceName":"sourcebranches","routeTemplate":"{project}/_apis/{area}/definitions/{definitionId}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"86cee25a-68ba-4ba3-9171-8ad6ffc6df93","area":"Release","resourceName":"tags","routeTemplate":"{project}/_apis/{area}/{resource}","resourceVersion":1,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"3d21b4c8-c32e-45b2-a7cb-770a369012f4","area":"Release","resourceName":"tags","routeTemplate":"{project}/_apis/{area}/definitions/{releaseDefinitionId}/{resource}/{*tag}","resourceVersion":1,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"e3c30451-f373-45bf-9cf5-afe941256aad","area":"DeploymentTracking","resourceName":"deploymentresources","routeTemplate":"{project}/_apis/{area}/{resource}/{resourceId}","resourceVersion":1,"minVersion":"4.1","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"36b276e0-3c70-4320-a63c-1a2e1466a0d1","area":"Release","resourceName":"tasks","routeTemplate":"{project}/_apis/{area}/releases/{releaseId}/environments/{environmentId}/{resource}","resourceVersion":2,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"4259191d-4b0a-4409-9fb3-09f22ab9bc47","area":"Release","resourceName":"tasks","routeTemplate":"{project}/_apis/{area}/releases/{releaseId}/environments/{environmentId}/deployPhases/{releaseDeployPhaseId}/{resource}","resourceVersion":2,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"}
]}`

type releaseTrackingSeen struct {
	path, query, accept string
}

// releaseTrackingServer answers the location discovery and then replies to every GET with status and body.
func releaseTrackingServer(t *testing.T, status int, body string) (Client, *releaseTrackingSeen) {
	t.Helper()
	seen := &releaseTrackingSeen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(releaseTrackingLocationsBody))
			return
		}
		assert.Equal(t, http.MethodGet, r.Method)
		seen.path, seen.query, seen.accept = r.URL.Path, r.URL.RawQuery, r.Header.Get("Accept")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return &ClientImpl{Client: *azuredevops.NewClient(azuredevops.NewAnonymousConnection(srv.URL), srv.URL)}, seen
}

func releaseTrackingStr(s string) *string { return &s }
func releaseTrackingInt(i int) *int       { return &i }

func TestReleaseTracking_GetSourceBranches(t *testing.T) {
	c, seen := releaseTrackingServer(t, http.StatusOK, `{"count":2,"value":["refs/heads/main","refs/heads/dev"]}`)
	got, err := c.GetSourceBranches(context.Background(), GetSourceBranchesArgs{Project: releaseTrackingStr("proj"), DefinitionID: releaseTrackingInt(7)})
	require.NoError(t, err)
	assert.Equal(t, []string{"refs/heads/main", "refs/heads/dev"}, got)
	assert.Equal(t, "/proj/_apis/Release/definitions/7/sourcebranches", seen.path)
	assert.Contains(t, seen.accept, "api-version=7.1-preview.1")
}

func TestReleaseTracking_GetProjectAndDefinitionTags(t *testing.T) {
	c, seen := releaseTrackingServer(t, http.StatusOK, `{"count":1,"value":["blue"]}`)
	got, err := c.GetProjectTags(context.Background(), GetProjectTagsArgs{Project: releaseTrackingStr("proj")})
	require.NoError(t, err)
	assert.Equal(t, []string{"blue"}, got)
	assert.Equal(t, "/proj/_apis/Release/tags", seen.path)

	got, err = c.GetDefinitionTags(context.Background(), GetDefinitionTagsArgs{Project: releaseTrackingStr("proj"), DefinitionID: releaseTrackingInt(3)})
	require.NoError(t, err)
	assert.Equal(t, []string{"blue"}, got)
	assert.Equal(t, "/proj/_apis/Release/definitions/3/tags", seen.path)
}

func TestReleaseTracking_EmptyListIsNotAnError(t *testing.T) {
	c, _ := releaseTrackingServer(t, http.StatusOK, `{"count":0,"value":[]}`)
	got, err := c.GetProjectTags(context.Background(), GetProjectTagsArgs{Project: releaseTrackingStr("proj")})
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestReleaseTracking_GetDeploymentResourceReturnsRawBody(t *testing.T) {
	c, seen := releaseTrackingServer(t, http.StatusOK, `{"id":5,"name":"web-01"}`)
	got, err := c.GetDeploymentResource(context.Background(), GetDeploymentResourceArgs{Project: releaseTrackingStr("proj"), ResourceID: releaseTrackingInt(5)})
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":5,"name":"web-01"}`, string(got))
	assert.Equal(t, "/proj/_apis/DeploymentTracking/deploymentresources/5", seen.path)
	assert.Contains(t, seen.accept, "api-version=7.1-preview.1")
}

func TestReleaseTracking_GetEnvironmentTasks(t *testing.T) {
	body := `{"count":1,"value":[{"id":11,"name":"Delay","status":"succeeded","rank":1,"agentName":"Hosted Agent","task":{"id":"28782b92-5e8e-4458-9751-a71cd1492bae","name":"Delay","version":"1.0.1"}}]}`
	c, seen := releaseTrackingServer(t, http.StatusOK, body)

	got, err := c.GetEnvironmentTasks(context.Background(), GetEnvironmentTasksArgs{
		Project: releaseTrackingStr("proj"), ReleaseID: releaseTrackingInt(4), EnvironmentID: releaseTrackingInt(9), AttemptID: releaseTrackingInt(2),
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, 11, *got[0].Id)
	assert.Equal(t, "Delay", *got[0].Task.Name)
	assert.Equal(t, "/proj/_apis/Release/releases/4/environments/9/tasks", seen.path)
	assert.Equal(t, "attemptId=2", seen.query)
	assert.Contains(t, seen.accept, "api-version=7.1-preview.2")

	_, err = c.GetEnvironmentTasks(context.Background(), GetEnvironmentTasksArgs{
		Project: releaseTrackingStr("proj"), ReleaseID: releaseTrackingInt(4), EnvironmentID: releaseTrackingInt(9), DeployPhaseID: releaseTrackingInt(6),
	})
	require.NoError(t, err)
	assert.Equal(t, "/proj/_apis/Release/releases/4/environments/9/deployPhases/6/tasks", seen.path)
	assert.Equal(t, "", seen.query)
}

func TestReleaseTracking_ServiceErrorIsReturned(t *testing.T) {
	c, _ := releaseTrackingServer(t, http.StatusNotFound, `{"message":"VS402939: Release with ID 1 does not exist."}`)
	_, err := c.GetEnvironmentTasks(context.Background(), GetEnvironmentTasksArgs{
		Project: releaseTrackingStr("proj"), ReleaseID: releaseTrackingInt(1), EnvironmentID: releaseTrackingInt(1),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not exist")

	_, err = c.GetDeploymentResource(context.Background(), GetDeploymentResourceArgs{Project: releaseTrackingStr("proj"), ResourceID: releaseTrackingInt(1)})
	require.Error(t, err)
}

func TestReleaseTracking_ArgumentsAreChecked(t *testing.T) {
	c, _ := releaseTrackingServer(t, http.StatusOK, `{"count":0,"value":[]}`)
	ctx := context.Background()
	_, err := c.GetSourceBranches(ctx, GetSourceBranchesArgs{DefinitionID: releaseTrackingInt(1)})
	require.Error(t, err)
	_, err = c.GetSourceBranches(ctx, GetSourceBranchesArgs{Project: releaseTrackingStr("p")})
	require.Error(t, err)
	_, err = c.GetProjectTags(ctx, GetProjectTagsArgs{Project: releaseTrackingStr("")})
	require.Error(t, err)
	_, err = c.GetDefinitionTags(ctx, GetDefinitionTagsArgs{Project: releaseTrackingStr("p")})
	require.Error(t, err)
	_, err = c.GetDeploymentResource(ctx, GetDeploymentResourceArgs{Project: releaseTrackingStr("p")})
	require.Error(t, err)
	_, err = c.GetEnvironmentTasks(ctx, GetEnvironmentTasksArgs{Project: releaseTrackingStr("p"), ReleaseID: releaseTrackingInt(1)})
	require.Error(t, err)
}
