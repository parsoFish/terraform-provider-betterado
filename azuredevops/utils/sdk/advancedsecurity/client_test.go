//go:build all || advancedsecurity

package advancedsecurity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// advsecRecordedRequest is the last data request the test server saw.
type advsecRecordedRequest struct {
	method, path, apiVersion, body string
}

func advsecTestLocations() []map[string]any {
	return []map[string]any{
		{"id": orgEnablementLocationID, "area": "Management", "resourceName": "OrgEnablement", "routeTemplate": "_apis/{area}/enablement", "resourceVersion": 3, "minVersion": "7.1", "maxVersion": "7.2", "releasedVersion": "7.1"},
		{"id": projectEnablementLocationID, "area": "Management", "resourceName": "ProjectEnablement", "routeTemplate": "{project}/_apis/{area}/enablement", "resourceVersion": 3, "minVersion": "7.1", "maxVersion": "7.2", "releasedVersion": "7.1"},
		{"id": repoEnablementLocationID, "area": "Management", "resourceName": "RepoEnablement", "routeTemplate": "{project}/_apis/{area}/repositories/{repository}/enablement", "resourceVersion": 3, "minVersion": "7.1", "maxVersion": "7.2", "releasedVersion": "7.1"},
	}
}

func advsecTestClient(t *testing.T, status int, responseBody string, got *advsecRecordedRequest) Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_ = json.NewEncoder(w).Encode(map[string]any{"count": 3, "value": advsecTestLocations()})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		*got = advsecRecordedRequest{method: r.Method, path: r.URL.Path, apiVersion: r.Header.Get("Accept"), body: string(raw)}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(server.Close)
	return NewClient(&azuredevops.Connection{BaseUrl: server.URL, SuppressFedAuthRedirect: true})
}

func advsecBool(v bool) *bool { return &v }

func TestAdvancedSecurityClient_GetRepositoryEnablement(t *testing.T) {
	var got advsecRecordedRequest
	c := advsecTestClient(t, http.StatusOK, `{"isBundledSKU":false,"projectId":"p1","repositoryId":"r1",
		"secretProtectionFeatures":{"secretProtectionEnabled":true,"secretProtectionEnablementLastChangedDate":"2026-01-31T06:37:10.5666667Z","secretProtectionChangedBy":"u1"},
		"codeSecurityFeatures":{"codeSecurityEnabled":false,"dependabotEnabled":null,"codeQLEnabled":true}}`, &got)

	repo, err := c.GetRepositoryEnablement(context.Background(), "Contoso Web", "r1")
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, got.method)
	assert.Equal(t, "/Contoso Web/_apis/Management/repositories/r1/enablement", got.path)
	assert.Contains(t, got.apiVersion, "api-version="+APIVersion)
	assert.Equal(t, "7.2-preview.3", APIVersion)
	require.NotNil(t, repo.SecretProtectionFeatures)
	assert.True(t, *repo.SecretProtectionFeatures.SecretProtectionEnabled)
	assert.Equal(t, "u1", *repo.SecretProtectionFeatures.SecretProtectionChangedBy)
	require.NotNil(t, repo.CodeSecurityFeatures)
	assert.False(t, *repo.CodeSecurityFeatures.CodeSecurityEnabled)
	assert.Nil(t, repo.CodeSecurityFeatures.DependabotEnabled, "a null flag stays nil")
	assert.True(t, *repo.CodeSecurityFeatures.CodeQLEnabled)
}

func TestAdvancedSecurityClient_UpdateRepositoryEnablement_SendsOnlySetFields(t *testing.T) {
	var got advsecRecordedRequest
	c := advsecTestClient(t, http.StatusOK, `{}`, &got)

	err := c.UpdateRepositoryEnablement(context.Background(), "p1", "r1", RepoEnablement{
		SecretProtectionFeatures: &SecretProtectionFeatures{SecretProtectionEnabled: advsecBool(false)},
		CodeSecurityFeatures:     &CodeSecurityFeatures{CodeQLEnabled: advsecBool(true)},
	})
	require.NoError(t, err)
	assert.Equal(t, http.MethodPatch, got.method)
	assert.Equal(t, "/p1/_apis/Management/repositories/r1/enablement", got.path)
	assert.JSONEq(t, `{"secretProtectionFeatures":{"secretProtectionEnabled":false},"codeSecurityFeatures":{"codeQLEnabled":true}}`, got.body,
		"false is sent, unset fields are left out")
}

func TestAdvancedSecurityClient_OrganizationEnablement(t *testing.T) {
	var got advsecRecordedRequest
	c := advsecTestClient(t, http.StatusOK, `{"isBundledSKU":false,
		"enablementOnCreateSettings":{"enableSecretProtectionOnCreate":true,"enableCodeSecurityOnCreate":false},
		"reposEnablementStatus":[{"projectId":"p1","repositoryId":"r1","secretProtectionFeatures":{"secretProtectionEnabled":false},"codeSecurityFeatures":{"codeSecurityEnabled":false}}]}`, &got)

	org, err := c.GetOrganizationEnablement(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Management/enablement", got.path)
	assert.Contains(t, got.apiVersion, "api-version=7.2-preview.3")
	assert.True(t, *org.EnablementOnCreateSettings.EnableSecretProtectionOnCreate)
	require.NotNil(t, org.ReposEnablementStatus)
	require.Len(t, *org.ReposEnablementStatus, 1)
	assert.Equal(t, "r1", *(*org.ReposEnablementStatus)[0].RepositoryID)

	require.NoError(t, c.UpdateOrganizationEnablement(context.Background(), ScopeEnablementUpdate{
		EnablementOnCreateSettings: &EnablementOnCreateSettings{EnableCodeSecurityOnCreate: advsecBool(false)},
	}))
	assert.Equal(t, http.MethodPatch, got.method)
	assert.JSONEq(t, `{"enablementOnCreateSettings":{"enableCodeSecurityOnCreate":false}}`, got.body)
}

func TestAdvancedSecurityClient_ProjectEnablement(t *testing.T) {
	var got advsecRecordedRequest
	c := advsecTestClient(t, http.StatusOK, `{"enablementOnCreateSettings":{"enableSecretProtectionOnCreate":false,"enableCodeSecurityOnCreate":true}}`, &got)

	project, err := c.GetProjectEnablement(context.Background(), "p1")
	require.NoError(t, err)
	assert.Equal(t, "/p1/_apis/Management/enablement", got.path)
	assert.True(t, *project.EnablementOnCreateSettings.EnableCodeSecurityOnCreate)

	require.NoError(t, c.UpdateProjectEnablement(context.Background(), "p1", ScopeEnablementUpdate{
		EnablementOnCreateSettings: &EnablementOnCreateSettings{EnableSecretProtectionOnCreate: advsecBool(true)},
	}))
	assert.Equal(t, "/p1/_apis/Management/enablement", got.path)
	assert.JSONEq(t, `{"enablementOnCreateSettings":{"enableSecretProtectionOnCreate":true}}`, got.body)
}

func TestAdvancedSecurityClient_ReturnsTheServiceError(t *testing.T) {
	var got advsecRecordedRequest
	c := advsecTestClient(t, http.StatusNotFound, `{"message":"RepositoryNotFoundException"}`, &got)

	_, err := c.GetRepositoryEnablement(context.Background(), "p1", "r1")
	require.Error(t, err)
	var wrapped azuredevops.WrappedError
	require.ErrorAs(t, err, &wrapped)
	require.NotNil(t, wrapped.StatusCode)
	assert.Equal(t, http.StatusNotFound, *wrapped.StatusCode)
	assert.Error(t, c.UpdateRepositoryEnablement(context.Background(), "p1", "r1", RepoEnablement{}))
}

func TestAdvancedSecurityClient_RejectsEmptySegments(t *testing.T) {
	var got advsecRecordedRequest
	c := advsecTestClient(t, http.StatusOK, `{}`, &got)

	_, err := c.GetProjectEnablement(context.Background(), " ")
	assert.Error(t, err)
	_, err = c.GetRepositoryEnablement(context.Background(), "p1", "")
	assert.Error(t, err)
	assert.Empty(t, got.method, "nothing was sent")
}

func TestAdvancedSecurityUnavailableClient(t *testing.T) {
	c := UnavailableClient{}
	_, err := c.GetOrganizationEnablement(context.Background())
	assert.ErrorContains(t, err, "not available")
	assert.Error(t, c.UpdateRepositoryEnablement(context.Background(), "p", "r", RepoEnablement{}))
}
