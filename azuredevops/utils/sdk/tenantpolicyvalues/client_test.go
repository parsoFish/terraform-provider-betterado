//go:build all || tenantpolicy

package tenantpolicyvalues

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type tenantPolicyValuesSeen struct{ method, path, accept, contentType, body string }

func tenantPolicyValuesTestClient(t *testing.T, status int, responseBody string, seen *tenantPolicyValuesSeen) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*seen = tenantPolicyValuesSeen{r.Method, r.URL.EscapedPath(), r.Header.Get("Accept"), r.Header.Get("Content-Type"), string(b)}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(srv.Close)
	return NewClient(azuredevops.NewAnonymousConnection(srv.URL))
}

func TestTenantPolicyValuesClient_GetPolicyNullIsNoValue(t *testing.T) {
	var seen tenantPolicyValuesSeen
	c := tenantPolicyValuesTestClient(t, http.StatusOK, "null", &seen)
	got, err := c.GetPolicy(context.Background(), "Policy.AllowOrgAccessOutsideTenant")
	require.NoError(t, err)
	assert.Nil(t, got)
	assert.Equal(t, http.MethodGet, seen.method)
	assert.Equal(t, "/_apis/TenantPolicy/Policies/Policy.AllowOrgAccessOutsideTenant", seen.path)
	assert.Contains(t, seen.accept, "api-version=7.1-preview.1")
}

func TestTenantPolicyValuesClient_GetPolicyDecodesTheShapes(t *testing.T) {
	cases := map[string]struct {
		body string
		want *Policy
	}{
		"bare boolean":      {`{"name":"Policy.X","value":true}`, &Policy{Name: "Policy.X", Value: true}},
		"text value":        {`{"name":"Policy.X","value":"False"}`, &Policy{Name: "Policy.X", Value: false}},
		"wrapped":           {`{"policy":{"name":"Policy.X","value":true}}`, &Policy{Name: "Policy.X", Value: true}},
		"byte order mark":   {"\xef\xbb\xbf" + `{"value":true}`, &Policy{Name: "Policy.X", Value: true}},
		"undefined":         {`{"name":"Policy.X","value":true,"isValueUndefined":true}`, nil},
		"value missing":     {`{"name":"Policy.X"}`, nil},
		"empty body":        {``, nil},
		"null value":        {`{"name":"Policy.X","value":null}`, nil},
		"wrapped undefined": {`{"policy":{"isValueUndefined":true}}`, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var seen tenantPolicyValuesSeen
			c := tenantPolicyValuesTestClient(t, http.StatusOK, tc.body, &seen)
			got, err := c.GetPolicy(context.Background(), "Policy.X")
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestTenantPolicyValuesClient_GetPolicyRejectsWhatItCannotRead(t *testing.T) {
	var seen tenantPolicyValuesSeen
	c := tenantPolicyValuesTestClient(t, http.StatusOK, `{"value":"maybe"}`, &seen)
	_, err := c.GetPolicy(context.Background(), "Policy.X")
	require.ErrorContains(t, err, "not a boolean")

	c = tenantPolicyValuesTestClient(t, http.StatusOK, `[1]`, &seen)
	_, err = c.GetPolicy(context.Background(), "Policy.X")
	require.ErrorContains(t, err, "decoding tenant policy")
}

func TestTenantPolicyValuesClient_ServiceErrorsAreReturned(t *testing.T) {
	var seen tenantPolicyValuesSeen
	c := tenantPolicyValuesTestClient(t, http.StatusForbidden, `{"message":"no tenant admin"}`, &seen)
	_, err := c.GetPolicy(context.Background(), "Policy.X")
	require.ErrorContains(t, err, "no tenant admin")
	err = c.SetPolicy(context.Background(), "Policy.X", true)
	require.ErrorContains(t, err, "no tenant admin")
}

func TestTenantPolicyValuesClient_SetPolicySendsAPatch(t *testing.T) {
	var seen tenantPolicyValuesSeen
	c := tenantPolicyValuesTestClient(t, http.StatusOK, "", &seen)
	require.NoError(t, c.SetPolicy(context.Background(), "Policy.AllowOrgAccessOutsideTenant", true))
	assert.Equal(t, http.MethodPatch, seen.method)
	assert.Equal(t, "/_apis/TenantPolicy/Policies/Policy.AllowOrgAccessOutsideTenant", seen.path)
	assert.JSONEq(t, `{"policy":{"name":"Policy.AllowOrgAccessOutsideTenant","value":true}}`, seen.body)
	assert.Contains(t, seen.contentType, "application/json")
}

func TestTenantPolicyValuesClient_RefusesAnEmptyName(t *testing.T) {
	var seen tenantPolicyValuesSeen
	c := tenantPolicyValuesTestClient(t, http.StatusOK, "null", &seen)
	_, err := c.GetPolicy(context.Background(), " ")
	require.Error(t, err)
	require.Error(t, c.SetPolicy(context.Background(), "", true))
	assert.Empty(t, seen.method, "nothing is sent")
}

func TestTenantPolicyValuesVsspsBaseURL(t *testing.T) {
	assert.Equal(t, "https://vssps.dev.azure.com/Fabrikam", vsspsBaseURL("https://dev.azure.com/Fabrikam/"))
	assert.Equal(t, "https://fabrikam.vssps.visualstudio.com", vsspsBaseURL("https://fabrikam.visualstudio.com"))
	assert.Equal(t, "http://127.0.0.1:1234", vsspsBaseURL("http://127.0.0.1:1234/"))
}

func TestTenantPolicyValuesUnavailableClient(t *testing.T) {
	_, err := UnavailableClient{}.GetPolicy(context.Background(), "x")
	require.Error(t, err)
	require.Error(t, UnavailableClient{}.SetPolicy(context.Background(), "x", true))
}
