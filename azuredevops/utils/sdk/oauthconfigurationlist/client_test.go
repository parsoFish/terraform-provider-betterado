//go:build all || serviceendpoint

package oauthconfigurationlist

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

// newOAuthConfigurationListTestServer answers the location discovery (OPTIONS)
// and the list route of the service endpoint area, recording the list request.
func newOAuthConfigurationListTestServer(t *testing.T, listStatus int, listBody string, got *http.Request) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_ = json.NewEncoder(w).Encode(map[string]any{"count": 1, "value": []map[string]any{{
				"id": locationID, "area": "serviceendpoint", "resourceName": "oauthconfiguration",
				"routeTemplate": "_apis/{area}/{resource}/{configurationId}", "resourceVersion": 1,
				"minVersion": "5.0", "maxVersion": "7.2", "releasedVersion": "0.0",
			}}})
			return
		}
		*got = *r.Clone(context.Background())
		w.WriteHeader(listStatus)
		_, _ = w.Write([]byte(listBody))
	}))
	t.Cleanup(server.Close)
	return server
}

func newOAuthConfigurationListTestClient(server *httptest.Server) Client {
	return NewClient(context.Background(), &azuredevops.Connection{BaseUrl: server.URL, SuppressFedAuthRedirect: true})
}

func TestListOAuthConfigurations_SendsTheFiltersAndDecodesTheCollection(t *testing.T) {
	var got http.Request
	server := newOAuthConfigurationListTestServer(t, http.StatusOK, `{"count":2,"value":[
		{"id":"aaaaaaaa-0000-0000-0000-000000000001","name":"one","endpointType":"github","url":"https://github.com","clientId":"cid"},
		{"id":"bbbbbbbb-0000-0000-0000-000000000002","name":"two","endpointType":"bitbucket"}]}`, &got)

	configurations, err := newOAuthConfigurationListTestClient(server).ListOAuthConfigurations(context.Background(), "github", "use")
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, got.Method)
	assert.Equal(t, "/_apis/serviceendpoint/oauthconfiguration", got.URL.Path, "the optional configuration id segment is left out of a list")
	assert.Equal(t, "github", got.URL.Query().Get("endpointType"))
	assert.Equal(t, "use", got.URL.Query().Get("actionFilter"))
	require.Len(t, configurations, 2)
	assert.Equal(t, "one", *configurations[0].Name)
	assert.Equal(t, "cid", *configurations[0].ClientId)
	assert.Equal(t, "bitbucket", *configurations[1].EndpointType)
}

func TestListOAuthConfigurations_EmptyFiltersAreNotSent(t *testing.T) {
	var got http.Request
	server := newOAuthConfigurationListTestServer(t, http.StatusOK, `{"count":0,"value":[]}`, &got)

	configurations, err := newOAuthConfigurationListTestClient(server).ListOAuthConfigurations(context.Background(), "", "")
	require.NoError(t, err)
	assert.Empty(t, configurations)
	assert.Empty(t, got.URL.RawQuery)
}

func TestListOAuthConfigurations_ReturnsTheServiceError(t *testing.T) {
	var got http.Request
	server := newOAuthConfigurationListTestServer(t, http.StatusForbidden, `{"message":"no access"}`, &got)

	_, err := newOAuthConfigurationListTestClient(server).ListOAuthConfigurations(context.Background(), "", "")
	require.Error(t, err)
}
