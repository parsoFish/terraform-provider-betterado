//go:build all || data_hub_license || data_resource_usage

package taskagentusage

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// taskagentUsageServer answers the location discovery of the two routes and records the GET it gets.
func taskagentUsageServer(t *testing.T, status int, body string) (*httptest.Server, *http.Request) {
	t.Helper()
	var seen http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			locations := []map[string]any{
				{
					"id": hubLicenseLocationID, "area": "distributedtask", "resourceName": "hublicense",
					"routeTemplate": "_apis/{area}/{resource}/{hubName}", "resourceVersion": 3,
					"minVersion": "3.0", "maxVersion": "7.2", "releasedVersion": "7.1",
				},
				{
					"id": resourceUsageLocationID, "area": "distributedtask", "resourceName": "resourceusage",
					"routeTemplate": "_apis/{area}/{resource}", "resourceVersion": 2,
					"minVersion": "4.1", "maxVersion": "7.2", "releasedVersion": "0.0",
				},
			}
			assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"count": len(locations), "value": locations}))
			return
		}
		seen = *r.Clone(context.Background())
		w.WriteHeader(status)
		_, err := w.Write([]byte(body))
		assert.NoError(t, err)
	}))
	t.Cleanup(server.Close)
	return server, &seen
}

func taskagentUsageClient(server *httptest.Server) Client {
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(server.URL))
}

func TestUnitTaskagentUsageClient_GetHubLicense(t *testing.T) {
	server, seen := taskagentUsageServer(t, http.StatusOK, `{"freeLicenseCount":1,"totalLicenseCount":2,"hostedLicensesArePremium":false}`)
	hub, yes := "Build", true

	got, err := taskagentUsageClient(server).GetHubLicense(context.Background(), GetHubLicenseArgs{HubName: &hub, IncludeEnterpriseUsersCount: &yes})
	require.NoError(t, err)

	assert.Equal(t, "/_apis/distributedtask/hublicense/Build", seen.URL.Path)
	assert.Equal(t, "true", seen.URL.Query().Get("includeEnterpriseUsersCount"))
	assert.Empty(t, seen.URL.Query().Get("includeHostedAgentMinutes"))
	assert.Contains(t, seen.Header.Get("Accept"), "api-version=7.1-preview.3")
	require.NotNil(t, got.FreeLicenseCount)
	assert.Equal(t, 1, *got.FreeLicenseCount)
	require.NotNil(t, got.HostedLicensesArePremium)
	assert.False(t, *got.HostedLicensesArePremium)
}

func TestUnitTaskagentUsageClient_GetHubLicense_RequiresAHubName(t *testing.T) {
	server, _ := taskagentUsageServer(t, http.StatusOK, `{}`)
	_, err := taskagentUsageClient(server).GetHubLicense(context.Background(), GetHubLicenseArgs{})
	require.Error(t, err)
	empty := ""
	_, err = taskagentUsageClient(server).GetHubLicense(context.Background(), GetHubLicenseArgs{HubName: &empty})
	require.Error(t, err)
}

func TestUnitTaskagentUsageClient_GetResourceUsage_UsesThePreviewVersion(t *testing.T) {
	server, seen := taskagentUsageServer(t, http.StatusOK,
		`{"resourceLimit":{"parallelismTag":"Private","totalCount":1,"resourceLimitsData":{"FreeCount":"1"}},"usedCount":0}`)
	tag, hosted, running := "Private", false, true

	got, err := taskagentUsageClient(server).GetResourceUsage(context.Background(),
		GetResourceUsageArgs{ParallelismTag: &tag, PoolIsHosted: &hosted, IncludeRunningRequests: &running})
	require.NoError(t, err)

	assert.Equal(t, "/_apis/distributedtask/resourceusage", seen.URL.Path)
	assert.Equal(t, "Private", seen.URL.Query().Get("parallelismTag"))
	assert.Equal(t, "false", seen.URL.Query().Get("poolIsHosted"))
	assert.Equal(t, "true", seen.URL.Query().Get("includeRunningRequests"))
	assert.Contains(t, seen.Header.Get("Accept"), "api-version=7.1-preview.2")
	require.NotNil(t, got.ResourceLimit)
	assert.Equal(t, "Private", *got.ResourceLimit.ParallelismTag)
	assert.Equal(t, "1", (*got.ResourceLimit.ResourceLimitsData)["FreeCount"])
}

func TestUnitTaskagentUsageClient_GetResourceUsage_NullLimit(t *testing.T) {
	server, _ := taskagentUsageServer(t, http.StatusOK, `{"resourceLimit":null,"usedCount":0}`)
	got, err := taskagentUsageClient(server).GetResourceUsage(context.Background(), GetResourceUsageArgs{})
	require.NoError(t, err)
	assert.Nil(t, got.ResourceLimit)
}

func TestUnitTaskagentUsageClient_ReturnsAnApiError(t *testing.T) {
	server, _ := taskagentUsageServer(t, http.StatusForbidden, `{"message":"no access"}`)
	hub := "Build"
	_, err := taskagentUsageClient(server).GetHubLicense(context.Background(), GetHubLicenseArgs{HubName: &hub})
	require.Error(t, err)
	_, err = taskagentUsageClient(server).GetResourceUsage(context.Background(), GetResourceUsageArgs{})
	require.Error(t, err)
}
