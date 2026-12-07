//go:build all || releaseorgsettings

package releaseorgsettings

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const releaseOrgSettingsLocationsBody = `{"count":1,"value":[{"id":"d156c759-ca4e-492b-90d4-db03971796ea","area":"Release","resourceName":"orgPipelineReleaseSettings","routeTemplate":"_apis/{area}/{resource}","resourceVersion":1,"minVersion":"6.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`

// releaseOrgSettingsTestClient answers the location lookup and the settings route.
// Every request body sent to the settings route is delivered on bodies.
func releaseOrgSettingsTestClient(t *testing.T, status int, body string, bodies chan<- string) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(releaseOrgSettingsLocationsBody))
		case strings.HasSuffix(r.URL.Path, "/_apis/Release/orgPipelineReleaseSettings") &&
			(r.Method == http.MethodGet || r.Method == http.MethodPatch):
			if bodies != nil {
				sent, _ := io.ReadAll(r.Body)
				bodies <- r.Method + " " + string(sent)
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return &ClientImpl{Client: *azuredevops.NewClient(azuredevops.NewAnonymousConnection(srv.URL), srv.URL)}
}

func TestReleaseOrgSettingsClient_GetReadsBothFields(t *testing.T) {
	c := releaseOrgSettingsTestClient(t, http.StatusOK, `{"orgEnforceJobAuthScope":true,"hasManagePipelinePoliciesPermission":false}`, nil)
	got, err := c.GetOrgPipelineReleaseSettings(context.Background())
	require.NoError(t, err)
	require.NotNil(t, got.OrgEnforceJobAuthScope)
	require.NotNil(t, got.HasManagePipelinePoliciesPermission)
	assert.True(t, *got.OrgEnforceJobAuthScope)
	assert.False(t, *got.HasManagePipelinePoliciesPermission)
}

func TestReleaseOrgSettingsClient_GetReturnsServiceErrors(t *testing.T) {
	c := releaseOrgSettingsTestClient(t, http.StatusBadRequest, `{"message":"Value cannot be null.\r\nParameter name: securityNamespace"}`, nil)
	_, err := c.GetOrgPipelineReleaseSettings(context.Background())
	require.Error(t, err)
}

func TestReleaseOrgSettingsClient_UpdatePatchesTheJSONBody(t *testing.T) {
	bodies := make(chan string, 1)
	c := releaseOrgSettingsTestClient(t, http.StatusOK, `{"orgEnforceJobAuthScope":true,"hasManagePipelinePoliciesPermission":true}`, bodies)
	enforce := true
	got, err := c.UpdateOrgPipelineReleaseSettings(context.Background(), UpdateOrgPipelineReleaseSettingsArgs{
		NewSettings: &release.OrgPipelineReleaseSettingsUpdateParameters{OrgEnforceJobAuthScope: &enforce},
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"orgEnforceJobAuthScope":true}`, strings.TrimPrefix(<-bodies, "PATCH "))
	require.NotNil(t, got.OrgEnforceJobAuthScope)
	assert.True(t, *got.OrgEnforceJobAuthScope)
}

func TestReleaseOrgSettingsClient_UpdateRequiresSettings(t *testing.T) {
	c := releaseOrgSettingsTestClient(t, http.StatusOK, `{}`, nil)
	_, err := c.UpdateOrgPipelineReleaseSettings(context.Background(), UpdateOrgPipelineReleaseSettingsArgs{})
	require.Error(t, err)
}
