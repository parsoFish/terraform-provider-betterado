//go:build all || organizationaccount

package organizationaccount

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const organizationAccountTestBody = `{
  "id": "11111111-2222-3333-4444-555555555555",
  "name": "contoso",
  "type": "Organization",
  "status": "Enabled",
  "preferredRegion": "CUS",
  "preferredGeography": "US",
  "collections": [{"id": "66666666-7777-8888-9999-000000000000", "name": "contoso", "data": {"k": "v"}}],
  "dateCreated": "2020-01-02T03:04:05.678Z",
  "lastUpdated": "2021-01-02T03:04:05.678Z",
  "properties": {"a": "b", "n": 3}
}`

func organizationAccountTestClient(t *testing.T, status int, body string) (*ClientImpl, string, *http.Request) {
	t.Helper()
	var seen http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = *r.Clone(r.Context())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}, srv.URL, &seen
}

func TestOrganizationAccountClient_GetOrganization(t *testing.T) {
	c, base, seen := organizationAccountTestClient(t, http.StatusOK, organizationAccountTestBody)
	org, err := c.getOrganization(context.Background(), base+"/_apis/Organization/Organizations/Me")
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, seen.Method)
	assert.Equal(t, "/_apis/Organization/Organizations/Me", seen.URL.Path)
	assert.Contains(t, seen.Header.Get("Accept"), "api-version=7.1-preview.1")
	require.NotNil(t, org.Id)
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", *org.Id)
	assert.Equal(t, "contoso", *org.Name)
	assert.Equal(t, "Organization", *org.Type)
	assert.Equal(t, "CUS", *org.PreferredRegion)
	assert.Equal(t, "US", *org.PreferredGeography)
	require.NotNil(t, org.Collections)
	require.Len(t, *org.Collections, 1)
	assert.Equal(t, "v", (*org.Collections)[0].Data["k"])
	assert.Equal(t, "b", org.Properties["a"])
}

func TestOrganizationAccountClient_NotFoundIsWrappedError(t *testing.T) {
	c, base, _ := organizationAccountTestClient(t, http.StatusNotFound, `{"message":"gone"}`)
	_, err := c.getOrganization(context.Background(), base+"/_apis/Organization/Organizations/Me")
	require.Error(t, err)
	wrapped, ok := err.(azuredevops.WrappedError)
	require.True(t, ok, "got %T", err)
	require.NotNil(t, wrapped.StatusCode)
	assert.Equal(t, http.StatusNotFound, *wrapped.StatusCode)
}

func TestOrganizationAccountClient_RejectsBadOrganizationName(t *testing.T) {
	c := &ClientImpl{}
	for _, name := range []string{"", "a/b", "evil.example.com#", "-lead", "a b"} {
		_, err := c.GetOrganizationMe(context.Background(), name)
		require.Error(t, err, name)
	}
}
