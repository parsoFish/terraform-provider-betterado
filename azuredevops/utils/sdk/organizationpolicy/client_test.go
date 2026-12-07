//go:build all || organizationpolicy

package organizationpolicy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const organizationPolicyTestLocations = `{"count":3,"value":[` +
	`{"id":"d0ab077b-1b97-4f78-984c-cfe2d248fc79","area":"OrganizationPolicy","resourceName":"Policies","routeTemplate":"_apis/{area}/{resource}/{policyName}","resourceVersion":1,"minVersion":"3.0","maxVersion":"7.2","releasedVersion":"0.0"},` +
	`{"id":"222af71b-7280-4a95-80e4-dcb0deeac834","area":"OrganizationPolicy","resourceName":"PolicyInformation","routeTemplate":"_apis/{area}/{resource}/{policyName}","resourceVersion":1,"minVersion":"3.0","maxVersion":"7.2","releasedVersion":"0.0"},` +
	`{"id":"3353e165-a11e-43aa-9d88-14f2bb09b6d9","area":"Contribution","resourceName":"HierarchyQuery","routeTemplate":"_apis/{area}/{resource}/{scopeName}/{scopeValue}","resourceVersion":1,"minVersion":"5.0","maxVersion":"7.2","releasedVersion":"0.0"}]}`

const organizationPolicyTestProviderBody = `{"dataProviders":{"ms.vss-web.shared-data":null,"ms.vss-admin-web.organization-policies-data-provider":{"policies":{` +
	`"applicationConnection":[{"policy":{"name":"Policy.DisallowOAuthAuthentication","value":true,"effectiveValue":false,"parentPolicy":{"name":"Policy.DisallowOAuthAuthentication","value":false}},"description":"Third-party application access via OAuth"}],` +
	`"security":[{"policy":{"name":"Policy.AllowAnonymousAccess","value":false,"effectiveValue":false,"isValueUndefined":true}}]}}}}`

type organizationPolicyTestRequest struct {
	method, path, query, body string
}

// organizationPolicyTestClient serves the resource locations and answers every
// other request with status and body, recording the last one.
func organizationPolicyTestClient(t *testing.T, status int, responseBody string, seen *organizationPolicyTestRequest) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(organizationPolicyTestLocations))
			return
		}
		b, _ := io.ReadAll(r.Body)
		*seen = organizationPolicyTestRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(b)}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(srv.Close)
	return NewClient(azuredevops.NewAnonymousConnection(srv.URL))
}

func TestOrganizationPolicyClient_GetPolicyReadsTheDataProvider(t *testing.T) {
	var seen organizationPolicyTestRequest
	c := organizationPolicyTestClient(t, http.StatusOK, organizationPolicyTestProviderBody, &seen)

	got, err := c.GetPolicy(context.Background(), "Policy.DisallowOAuthAuthentication")
	require.NoError(t, err)
	assert.Equal(t, Policy{Name: "Policy.DisallowOAuthAuthentication", Value: true, EffectiveValue: false}, *got)

	assert.Equal(t, http.MethodPost, seen.method)
	assert.Equal(t, "/_apis/Contribution/HierarchyQuery", seen.path)
	assert.Contains(t, seen.body, "ms.vss-admin-web.organization-policies-data-provider")
	assert.Contains(t, seen.body, "/_settings/organizationPolicy")

	undefined, err := c.GetPolicy(context.Background(), "Policy.AllowAnonymousAccess")
	require.NoError(t, err)
	assert.True(t, undefined.IsValueUndefined)
	assert.False(t, undefined.Value)
}

func TestOrganizationPolicyClient_GetPolicyNotListed(t *testing.T) {
	var seen organizationPolicyTestRequest
	c := organizationPolicyTestClient(t, http.StatusOK, organizationPolicyTestProviderBody, &seen)

	_, err := c.GetPolicy(context.Background(), "Policy.LogAuditEvents")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrPolicyNotListed), "%v", err)
}

func TestOrganizationPolicyClient_GetPolicyEmptyProviderIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"absent": `{"dataProviders":{"ms.vss-web.shared-data":null}}`,
		"null":   `{"dataProviders":{"ms.vss-admin-web.organization-policies-data-provider":null}}`,
	} {
		t.Run(name, func(t *testing.T) {
			var seen organizationPolicyTestRequest
			c := organizationPolicyTestClient(t, http.StatusOK, body, &seen)
			_, err := c.GetPolicy(context.Background(), "Policy.AllowAnonymousAccess")
			require.Error(t, err)
			assert.False(t, errors.Is(err, ErrPolicyNotListed), "an empty provider is not 'not listed': %v", err)
		})
	}
}

func TestOrganizationPolicyClient_GetPolicyServiceError(t *testing.T) {
	var seen organizationPolicyTestRequest
	c := organizationPolicyTestClient(t, http.StatusForbidden, `{"message":"no"}`, &seen)
	_, err := c.GetPolicy(context.Background(), "Policy.AllowAnonymousAccess")
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrPolicyNotListed))
}

func TestOrganizationPolicyClient_GetPolicyInformation(t *testing.T) {
	var seen organizationPolicyTestRequest
	c := organizationPolicyTestClient(t, http.StatusOK, `{"name":"Policy.LogAuditEvents","description":"Log audit events","moreInfoLink":"https://example.invalid/audit"}`, &seen)

	got, err := c.GetPolicyInformation(context.Background(), "Policy.LogAuditEvents")
	require.NoError(t, err)
	assert.Equal(t, Information{Name: "Policy.LogAuditEvents", Description: "Log audit events", MoreInfoLink: "https://example.invalid/audit"}, *got)
	assert.Equal(t, http.MethodGet, seen.method)
	assert.Equal(t, "/_apis/OrganizationPolicy/PolicyInformation/Policy.LogAuditEvents", seen.path)
}

func TestOrganizationPolicyClient_GetPolicyInformationUnknownNameHasNoDescription(t *testing.T) {
	var seen organizationPolicyTestRequest
	c := organizationPolicyTestClient(t, http.StatusOK, `{"name":"Policy.Nothing"}`, &seen)
	got, err := c.GetPolicyInformation(context.Background(), "Policy.Nothing")
	require.NoError(t, err)
	assert.Empty(t, got.Description)
	assert.Empty(t, got.MoreInfoLink)
}

func TestOrganizationPolicyClient_SetPolicyPatchesTheNamedPolicy(t *testing.T) {
	var seen organizationPolicyTestRequest
	c := organizationPolicyTestClient(t, http.StatusOK, `{}`, &seen)

	require.NoError(t, c.SetPolicy(context.Background(), "Policy.DisallowSecureShell", true))
	assert.Equal(t, http.MethodPatch, seen.method)
	assert.Equal(t, "/_apis/OrganizationPolicy/Policies/Policy.DisallowSecureShell", seen.path)
	assert.JSONEq(t, `{"policy":{"name":"Policy.DisallowSecureShell","value":true}}`, seen.body)
}

func TestOrganizationPolicyClient_SetPolicyServiceError(t *testing.T) {
	var seen organizationPolicyTestRequest
	c := organizationPolicyTestClient(t, http.StatusBadRequest, `{"message":"bad"}`, &seen)
	require.Error(t, c.SetPolicy(context.Background(), "Policy.DisallowSecureShell", false))
}

func TestOrganizationPolicyClient_EmptyNameIsRefused(t *testing.T) {
	var seen organizationPolicyTestRequest
	c := organizationPolicyTestClient(t, http.StatusOK, `{}`, &seen)
	_, err := c.GetPolicy(context.Background(), " ")
	require.Error(t, err)
	_, err = c.GetPolicyInformation(context.Background(), "")
	require.Error(t, err)
	require.Error(t, c.SetPolicy(context.Background(), "", true))
	assert.Empty(t, seen.method, "no request is sent for an empty name")
}

func TestOrganizationPolicyUnavailableClient(t *testing.T) {
	u := UnavailableClient{Err: errors.New("no host")}
	_, err := u.GetPolicy(context.Background(), "x")
	assert.EqualError(t, err, "no host")
	_, err = u.GetPolicyInformation(context.Background(), "x")
	assert.EqualError(t, err, "no host")
	assert.EqualError(t, u.SetPolicy(context.Background(), "x", true), "no host")
	assert.Error(t, UnavailableClient{}.SetPolicy(context.Background(), "x", true))
}
