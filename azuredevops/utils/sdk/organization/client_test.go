//go:build all || organization

package organization

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOrganizationClient_VsspsBaseURL(t *testing.T) {
	cases := map[string]string{
		"https://dev.azure.com/Fabrikam":       "https://vssps.dev.azure.com",
		"https://dev.azure.com/Fabrikam/":      "https://vssps.dev.azure.com",
		"https://DEV.azure.com/Fabrikam":       "https://vssps.dev.azure.com",
		"http://127.0.0.1:4567/Fabrikam":       "http://127.0.0.1:4567",
		"https://ado.example.test/Contoso/web": "https://ado.example.test",
	}
	for in, want := range cases {
		got, err := organizationVsspsBaseURL(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, bad := range []string{"", "not a url", "dev.azure.com/Fabrikam"} {
		_, err := organizationVsspsBaseURL(bad)
		assert.Error(t, err, bad)
	}
}

func TestOrganizationClient_GetOrganization_UsesConnectionHostAndAPIVersion(t *testing.T) {
	var gotPath, gotAccept, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAccept, gotMethod = r.URL.Path, r.Header.Get("Accept"), r.Method
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"0b8c7d5e-0000-4000-8000-000000000001","name":"Fabrikam","status":"Enabled","dateCreated":"2024-06-19T08:45:11.26Z","lastUpdated":"2024-06-20T08:45:11.26Z","preferredRegion":"EAU","preferredGeography":"AU","properties":{"k":"v"},"data":{}}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL+"/Fabrikam"))
	org, err := c.GetOrganization(context.Background(), "Fabrikam")
	require.NoError(t, err)

	assert.Equal(t, http.MethodGet, gotMethod)
	assert.Equal(t, "/Fabrikam/_apis/Organization/Collections/Me", gotPath)
	assert.Contains(t, gotAccept, "api-version=7.1-preview")
	require.NotNil(t, org.Name)
	assert.Equal(t, "Fabrikam", *org.Name)
	require.NotNil(t, org.PreferredRegion)
	assert.Equal(t, "EAU", *org.PreferredRegion)
	assert.Equal(t, map[string]interface{}{"k": "v"}, org.Properties)
}

func TestOrganizationClient_GetOrganization_RejectsEmptyName(t *testing.T) {
	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection("https://dev.azure.com/Fabrikam"))
	org, err := c.GetOrganization(context.Background(), "")
	require.Error(t, err)
	assert.Nil(t, org)
}

func TestOrganizationClient_GetOrganization_ReturnsServerErrorAndNilOrganization(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"denied"}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL+"/Fabrikam"))
	org, err := c.GetOrganization(context.Background(), "Fabrikam")
	require.Error(t, err)
	assert.Nil(t, org)
}

func TestOrganizationClient_GetOrganization_BadBodyIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`<html>not json</html>`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL+"/Fabrikam"))
	org, err := c.GetOrganization(context.Background(), "Fabrikam")
	require.Error(t, err)
	assert.Nil(t, org)
}

func TestOrganizationClient_LegacyConnectionUsesTheOrganizationHost(t *testing.T) {
	c, ok := NewClient(context.Background(), azuredevops.NewAnonymousConnection("https://Fabrikam.visualstudio.com/")).(*ClientImpl)
	require.True(t, ok)
	assert.Equal(t, "https://fabrikam.vssps.visualstudio.com/_apis/Organization", c.OrgHostRoot)
	assert.Equal(t, "https://fabrikam.vssps.visualstudio.com/_apis/Organization", c.organizationAPIRoot("Fabrikam"))

	modern, ok := NewClient(context.Background(), azuredevops.NewAnonymousConnection("https://dev.azure.com/Fabrikam")).(*ClientImpl)
	require.True(t, ok)
	assert.Empty(t, modern.OrgHostRoot)
	assert.Equal(t, "https://vssps.dev.azure.com/Fabrikam/_apis/Organization", modern.organizationAPIRoot("Fabrikam"))
}

func TestOrganizationClient_GetOrganization_OnTheOrganizationHostHasNoOrganizationSegment(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"0b8c7d5e-0000-4000-8000-000000000001","name":"Fabrikam"}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)).(*ClientImpl)
	c.OrgHostRoot = srv.URL + "/_apis/Organization"
	_, err := c.GetOrganization(context.Background(), "Fabrikam")
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Organization/Collections/Me", gotPath)
}
