//go:build all || releasereads

package releasereads

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// releaseReadsLocations is the resource-location document of the four routes.
const releaseReadsLocations = `{"count":4,"value":[
 {"id":"8efc2a3c-1fc8-4f6d-9822-75e98cecb48f","area":"Release","resourceName":"types","routeTemplate":"{project}/_apis/{area}/artifacts/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
 {"id":"8dcf9fe9-ca37-4113-8ee1-37928e98407c","area":"Release","resourceName":"changes","routeTemplate":"{project}/_apis/{area}/releases/{releaseId}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
 {"id":"6b03b696-824e-4479-8eb2-6644a51aba89","area":"Release","resourceName":"environmenttemplates","routeTemplate":"{project}/_apis/{area}/definitions/{resource}","resourceVersion":4,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
 {"id":"12b5d21a-f54c-430e-a8c1-7515d196890e","area":"Release","resourceName":"definitionEnvironments","routeTemplate":"{project}/_apis/{area}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"}
]}`

// releaseReadsTestClient serves the location document and answers every GET with
// body, recording the last request URL.
func releaseReadsTestClient(t *testing.T, body string, status int) (Client, *string) {
	t.Helper()
	last := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(releaseReadsLocations))
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "unexpected "+r.Method, http.StatusTeapot)
			return
		}
		last = r.URL.String()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &ClientImpl{Client: *azuredevops.NewClient(conn, srv.URL)}, &last
}

func TestReleaseReadsGetArtifactTypes(t *testing.T) {
	c, last := releaseReadsTestClient(t, `{"count":1,"value":[{"name":"Build","displayName":"Build","isCommitsTraceabilitySupported":true,"inputDescriptors":[{"id":"project"}]}]}`, 200)
	project := "proj"
	got, err := c.GetArtifactTypes(context.Background(), GetArtifactTypesArgs{Project: &project})
	require.NoError(t, err)
	require.Len(t, *got, 1)
	assert.Equal(t, "Build", *(*got)[0].Name)
	assert.True(t, *(*got)[0].IsCommitsTraceabilitySupported)
	assert.Contains(t, *last, "/proj/_apis/Release/artifacts/types")
}

func TestReleaseReadsGetArtifactTypesRequiresProject(t *testing.T) {
	c, _ := releaseReadsTestClient(t, `{}`, 200)
	_, err := c.GetArtifactTypes(context.Background(), GetArtifactTypesArgs{})
	require.Error(t, err)
}

func TestReleaseReadsGetReleaseChanges(t *testing.T) {
	c, last := releaseReadsTestClient(t, `{"count":1,"value":[{"id":"abc123","message":"fix","changeType":"commit"}]}`, 200)
	project, alias := "proj", "_build"
	releaseID, base, top := 7, 5, 10
	got, err := c.GetReleaseChanges(context.Background(), GetReleaseChangesArgs{Project: &project, ReleaseID: &releaseID, BaseReleaseID: &base, Top: &top, ArtifactAlias: &alias})
	require.NoError(t, err)
	require.Len(t, *got, 1)
	assert.Equal(t, "abc123", *(*got)[0].Id)
	assert.Contains(t, *last, "/releases/7/changes")
	assert.Contains(t, *last, "baseReleaseId=5")
	assert.Contains(t, *last, "%24top=10")
	assert.Contains(t, *last, "artifactAlias=_build")
}

func TestReleaseReadsGetReleaseChangesRequiresReleaseID(t *testing.T) {
	c, _ := releaseReadsTestClient(t, `{}`, 200)
	project := "proj"
	_, err := c.GetReleaseChanges(context.Background(), GetReleaseChangesArgs{Project: &project})
	require.Error(t, err)
}

func TestReleaseReadsListEnvironmentTemplates(t *testing.T) {
	c, last := releaseReadsTestClient(t, `{"count":2,"value":[{"id":"00000000-0000-0000-0000-000000000000","name":"Empty job","category":"Empty","canDelete":false,"isDeleted":false},{"id":"c608de31-73e0-42a5-8d9c-8dec308a2db6","name":"Azure Service Fabric deployment","iconTaskId":"c6650aa0-185b-11e6-a47d-df93e7a34c64"}]}`, 200)
	project := "proj"
	deleted := true
	got, err := c.ListEnvironmentTemplates(context.Background(), ListEnvironmentTemplatesArgs{Project: &project, IsDeleted: &deleted})
	require.NoError(t, err)
	require.Len(t, *got, 2)
	assert.Equal(t, "Empty job", *(*got)[0].Name)
	assert.Equal(t, "c6650aa0-185b-11e6-a47d-df93e7a34c64", (*got)[1].IconTaskId.String())
	assert.Contains(t, *last, "/proj/_apis/Release/definitions/environmenttemplates")
	assert.Contains(t, *last, "isDeleted=true")
}

func TestReleaseReadsGetDefinitionEnvironments(t *testing.T) {
	c, last := releaseReadsTestClient(t, `{"count":1,"value":[{"definitionEnvironmentId":3,"definitionEnvironmentName":"Prod","releaseDefinitionId":9,"releaseDefinitionName":"Pipeline"}]}`, 200)
	project := "proj"
	tg := uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000001")
	filters := []string{"a", "b"}
	got, err := c.GetDefinitionEnvironments(context.Background(), GetDefinitionEnvironmentsArgs{Project: &project, TaskGroupID: &tg, PropertyFilters: &filters})
	require.NoError(t, err)
	require.Len(t, *got, 1)
	assert.Equal(t, 3, *(*got)[0].DefinitionEnvironmentId)
	assert.Contains(t, *last, "taskGroupId=aaaaaaaa-0000-0000-0000-000000000001")
	assert.Contains(t, *last, "propertyFilters=a%2Cb")
}

func TestReleaseReadsGetDefinitionEnvironmentsNeedsAFilter(t *testing.T) {
	c, last := releaseReadsTestClient(t, `{}`, 200)
	project := "proj"
	_, err := c.GetDefinitionEnvironments(context.Background(), GetDefinitionEnvironmentsArgs{Project: &project})
	require.Error(t, err)
	assert.Empty(t, *last, "no request may be sent without a filter")
}

func TestReleaseReadsServiceErrorIsReturned(t *testing.T) {
	c, _ := releaseReadsTestClient(t, `{"message":"boom","typeKey":"InvalidRequestException"}`, 400)
	project := "proj"
	_, err := c.GetArtifactTypes(context.Background(), GetArtifactTypesArgs{Project: &project})
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "boom"), err.Error())
}
