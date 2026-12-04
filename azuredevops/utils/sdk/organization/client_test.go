//go:build all || resource_organization_properties

package organization

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type organizationClientSeen struct {
	method      string
	path        string
	accept      string
	contentType string
	body        string
}

func organizationTestClient(t *testing.T, status int, response string, seen *organizationClientSeen) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seen.method, seen.path = r.Method, r.URL.Path
		seen.accept, seen.contentType = r.Header.Get("Accept"), r.Header.Get("Content-Type")
		seen.body = string(raw)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(srv.Close)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &ClientImpl{Client: *conn.GetClientByUrl(srv.URL), APIBaseURL: srv.URL + "/_apis/Organization"}
}

func TestGetParentOrganization_ReadsTheMeRecordWithItsProperties(t *testing.T) {
	var seen organizationClientSeen
	c := organizationTestClient(t, http.StatusOK,
		`{"id":"org-1","name":"contoso","properties":{"a":"1","n":2}}`, &seen)

	got, err := c.GetParentOrganization(context.Background(), "contoso")
	require.NoError(t, err)

	assert.Equal(t, http.MethodGet, seen.method)
	assert.Equal(t, "/_apis/Organization/Organizations/Me", seen.path)
	assert.Contains(t, seen.accept, "api-version=7.1-preview.1")
	require.NotNil(t, got.Id)
	assert.Equal(t, "org-1", *got.Id)
	assert.Equal(t, "1", got.Properties["a"])
	assert.EqualValues(t, 2, got.Properties["n"])
}

func TestUpdateOrganizationProperties_SendsAJSONPatchToThePropertiesRoute(t *testing.T) {
	var seen organizationClientSeen
	c := organizationTestClient(t, http.StatusOK, `{}`, &seen)

	err := c.UpdateOrganizationProperties(context.Background(), "contoso", "org-1", []PropertyPatchOperation{
		{Op: "add", Path: "/k", Value: "v"},
		{Op: "remove", Path: "/gone"},
	})
	require.NoError(t, err)

	assert.Equal(t, http.MethodPatch, seen.method)
	assert.Equal(t, "/_apis/Organization/Organizations/org-1/Properties", seen.path)
	assert.Contains(t, seen.contentType, "application/json-patch+json")
	assert.Contains(t, seen.accept, "api-version=7.1-preview.1")
	var ops []map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(seen.body), &ops))
	assert.Equal(t, []map[string]interface{}{
		{"op": "add", "path": "/k", "value": "v"},
		{"op": "remove", "path": "/gone"},
	}, ops)
}

func TestUpdateOrganizationProperties_ReturnsTheServiceError(t *testing.T) {
	var seen organizationClientSeen
	c := organizationTestClient(t, http.StatusBadRequest, `{"message":"bad property name"}`, &seen)

	err := c.UpdateOrganizationProperties(context.Background(), "contoso", "org-1", []PropertyPatchOperation{{Op: "add", Path: "/k", Value: "v"}})
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "bad property name"), err.Error())
}

func TestUpdateOrganizationProperties_RejectsEmptyArguments(t *testing.T) {
	var seen organizationClientSeen
	c := organizationTestClient(t, http.StatusOK, `{}`, &seen)

	require.Error(t, c.UpdateOrganizationProperties(context.Background(), "contoso", "", []PropertyPatchOperation{{Op: "add", Path: "/k", Value: "v"}}))
	require.Error(t, c.UpdateOrganizationProperties(context.Background(), "contoso", "org-1", nil))
	assert.Empty(t, seen.method, "nothing may be sent for invalid arguments")
}
