//go:build all || oauthconfiguration

package oauthconfiguration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	oauthTestLocationsBody = `{"count":1,"value":[{"id":"702edb4e-3952-43fe-a4eb-288938f3ba35","area":"serviceendpoint","resourceName":"oauthconfiguration","routeTemplate":"_apis/{area}/{resource}/{configurationId}","resourceVersion":1,"minVersion":"5.0","maxVersion":"7.2","releasedVersion":"0.0"}]}`
	oauthTestConfigID      = "33333333-3333-3333-3333-333333333333"
	oauthTestConfigBody    = `{"id":"` + oauthTestConfigID + `","name":"cfg","endpointType":"github","url":"https://github.com","clientId":"abc"}`
)

type oauthTestRequest struct {
	method, path, query, body, accept string
}

// oauthTestServer serves the resource-location document and answers every
// oauthconfiguration request with the given status and body, recording it.
func oauthTestServer(t *testing.T, status int, responseBody string, seen *oauthTestRequest) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(oauthTestLocationsBody))
			return
		}
		b, _ := io.ReadAll(r.Body)
		*seen = oauthTestRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(b), accept: r.Header.Get("Accept")}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func oauthTestParams() *serviceendpoint.OAuthConfigurationParams {
	name, kind, u, id, secret := "cfg", "github", "https://github.com", "abc", "s3cret"
	return &serviceendpoint.OAuthConfigurationParams{Name: &name, EndpointType: &kind, Url: &u, ClientId: &id, ClientSecret: &secret}
}

func TestCreateOAuthConfiguration_PostsParamsAndDecodesResponse(t *testing.T) {
	var seen oauthTestRequest
	c := oauthTestServer(t, http.StatusOK, oauthTestConfigBody, &seen)

	got, err := c.CreateOAuthConfiguration(context.Background(), CreateOAuthConfigurationArgs{ConfigurationParams: oauthTestParams()})
	require.NoError(t, err)

	assert.Equal(t, http.MethodPost, seen.method)
	assert.True(t, strings.HasSuffix(seen.path, "/_apis/serviceendpoint/oauthconfiguration"), seen.path)
	assert.Contains(t, seen.accept, "api-version=7.1-preview.1")
	var sent map[string]string
	require.NoError(t, json.Unmarshal([]byte(seen.body), &sent))
	assert.Equal(t, "s3cret", sent["clientSecret"])
	assert.Equal(t, "github", sent["endpointType"])
	require.NotNil(t, got.Id)
	assert.Equal(t, oauthTestConfigID, got.Id.String())
	assert.Nil(t, got.ClientSecret, "the service never returns the secret")
}

func TestGetUpdateDeleteOAuthConfiguration_UseTheConfigurationRoute(t *testing.T) {
	id := uuid.MustParse(oauthTestConfigID)
	cases := []struct {
		name   string
		method string
		call   func(c Client) (*serviceendpoint.OAuthConfiguration, error)
	}{
		{"get", http.MethodGet, func(c Client) (*serviceendpoint.OAuthConfiguration, error) {
			return c.GetOAuthConfiguration(context.Background(), GetOAuthConfigurationArgs{ConfigurationId: &id})
		}},
		{"update", http.MethodPut, func(c Client) (*serviceendpoint.OAuthConfiguration, error) {
			return c.UpdateOAuthConfiguration(context.Background(), UpdateOAuthConfigurationArgs{ConfigurationId: &id, ConfigurationParams: oauthTestParams()})
		}},
		{"delete", http.MethodDelete, func(c Client) (*serviceendpoint.OAuthConfiguration, error) {
			return c.DeleteOAuthConfiguration(context.Background(), DeleteOAuthConfigurationArgs{ConfigurationId: &id})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var seen oauthTestRequest
			c := oauthTestServer(t, http.StatusOK, oauthTestConfigBody, &seen)
			got, err := tc.call(c)
			require.NoError(t, err)
			assert.Equal(t, tc.method, seen.method)
			assert.True(t, strings.HasSuffix(seen.path, "/_apis/serviceendpoint/oauthconfiguration/"+oauthTestConfigID), seen.path)
			require.NotNil(t, got.Name)
			assert.Equal(t, "cfg", *got.Name)
		})
	}
}

func TestGetOAuthConfiguration_NotFoundIsAWrappedError(t *testing.T) {
	var seen oauthTestRequest
	c := oauthTestServer(t, http.StatusNotFound, `{"message":"gone","typeKey":"ServiceEndpointNotFoundException"}`, &seen)
	id := uuid.MustParse(oauthTestConfigID)
	_, err := c.GetOAuthConfiguration(context.Background(), GetOAuthConfigurationArgs{ConfigurationId: &id})
	require.Error(t, err)
	var wrapped azuredevops.WrappedError
	require.ErrorAs(t, err, &wrapped)
	require.NotNil(t, wrapped.StatusCode)
	assert.Equal(t, http.StatusNotFound, *wrapped.StatusCode)
}

func TestListOAuthConfigurations_SendsFilters(t *testing.T) {
	var seen oauthTestRequest
	c := oauthTestServer(t, http.StatusOK, `{"count":1,"value":[`+oauthTestConfigBody+`]}`, &seen)
	kind := "github"
	got, err := c.ListOAuthConfigurations(context.Background(), ListOAuthConfigurationsArgs{EndpointType: &kind})
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, seen.method)
	assert.Contains(t, seen.query, "endpointType=github")
	require.Len(t, *got, 1)
}

func TestOAuthConfigurationClient_RejectsMissingArguments(t *testing.T) {
	var seen oauthTestRequest
	c := oauthTestServer(t, http.StatusOK, "{}", &seen)
	ctx := context.Background()

	_, err := c.CreateOAuthConfiguration(ctx, CreateOAuthConfigurationArgs{})
	assert.Error(t, err)
	_, err = c.GetOAuthConfiguration(ctx, GetOAuthConfigurationArgs{})
	assert.Error(t, err)
	_, err = c.DeleteOAuthConfiguration(ctx, DeleteOAuthConfigurationArgs{})
	assert.Error(t, err)
	_, err = c.UpdateOAuthConfiguration(ctx, UpdateOAuthConfigurationArgs{})
	assert.Error(t, err)
	assert.Empty(t, seen.method, "no request may be sent for invalid arguments")
}
