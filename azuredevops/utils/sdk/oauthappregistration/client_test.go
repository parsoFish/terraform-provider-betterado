//go:build all || oauthappregistration

package oauthappregistration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const oauthAppRegistrationTestID = "44444444-4444-4444-4444-444444444444"

type oauthAppRegistrationTestRequest struct {
	method, path, query, body, accept, auth string
}

// oauthAppRegistrationTestClient answers every request with the given status
// and body and records the request.
func oauthAppRegistrationTestClient(t *testing.T, status int, responseBody string, seen *oauthAppRegistrationTestRequest) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*seen = oauthAppRegistrationTestRequest{
			method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(b),
			accept: r.Header.Get("Accept"), auth: r.Header.Get("Authorization"),
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(srv.Close)
	conn := &azuredevops.Connection{AuthProvider: azuredevops.NewAuthProviderPAT("pat"), BaseUrl: srv.URL}
	return NewClientWithBaseURL(conn, srv.URL)
}

func oauthAppRegistrationTestBody() string {
	return `{"registrationId":"` + oauthAppRegistrationTestID + `","registrationName":"app","clientType":"confidential","isValid":true,"secret":"must-not-leak"}`
}

func TestCreateRegistration_PostsBodyToTheRegistrationRoute(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusOK, oauthAppRegistrationTestBody(), &seen)
	name := "app"

	got, err := c.CreateRegistration(context.Background(), CreateRegistrationArgs{Registration: &delegatedauthorization.Registration{RegistrationName: &name}})
	require.NoError(t, err)

	assert.Equal(t, http.MethodPost, seen.method)
	assert.Equal(t, "/_apis/DelegatedAuth/Registration", seen.path)
	assert.Contains(t, seen.accept, "api-version=7.1")
	assert.NotEmpty(t, seen.auth)
	var sent map[string]any
	require.NoError(t, json.Unmarshal([]byte(seen.body), &sent))
	assert.Equal(t, "app", sent["registrationName"])
	require.NotNil(t, got.RegistrationId)
	assert.Equal(t, oauthAppRegistrationTestID, got.RegistrationId.String())
}

func TestCreateRegistration_RejectsNilRegistration(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusOK, "{}", &seen)
	_, err := c.CreateRegistration(context.Background(), CreateRegistrationArgs{})
	require.Error(t, err)
	assert.Empty(t, seen.method, "no request may be sent")
}

func TestUpdateRegistration_PutsBodyCarryingTheID(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusOK, oauthAppRegistrationTestBody(), &seen)
	id := uuid.MustParse(oauthAppRegistrationTestID)
	name := "renamed"

	got, err := c.UpdateRegistration(context.Background(), UpdateRegistrationArgs{Registration: &delegatedauthorization.Registration{RegistrationId: &id, RegistrationName: &name}})
	require.NoError(t, err)

	assert.Equal(t, http.MethodPut, seen.method)
	assert.Equal(t, "/_apis/DelegatedAuth/Registration", seen.path)
	var sent map[string]any
	require.NoError(t, json.Unmarshal([]byte(seen.body), &sent))
	assert.Equal(t, oauthAppRegistrationTestID, sent["registrationId"])
	assert.Equal(t, "renamed", sent["registrationName"])
	require.NotNil(t, got)
}

func TestUpdateRegistration_RequiresTheRegistrationID(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusOK, "{}", &seen)
	_, err := c.UpdateRegistration(context.Background(), UpdateRegistrationArgs{Registration: &delegatedauthorization.Registration{}})
	require.Error(t, err)
	assert.Empty(t, seen.method)
}

func TestUpdateRegistration_EmptyResponseBodyIsNotAnError(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusNoContent, "", &seen)
	id := uuid.MustParse(oauthAppRegistrationTestID)

	got, err := c.UpdateRegistration(context.Background(), UpdateRegistrationArgs{Registration: &delegatedauthorization.Registration{RegistrationId: &id}})
	require.NoError(t, err)
	assert.Nil(t, got, "an empty body yields no registration")
}

func TestGetRegistration_GetsByIDInTheRoute(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusOK, oauthAppRegistrationTestBody(), &seen)
	id := uuid.MustParse(oauthAppRegistrationTestID)

	got, err := c.GetRegistration(context.Background(), GetRegistrationArgs{RegistrationId: &id})
	require.NoError(t, err)

	assert.Equal(t, http.MethodGet, seen.method)
	assert.Equal(t, "/_apis/DelegatedAuth/Registration/"+oauthAppRegistrationTestID, seen.path)
	require.NotNil(t, got.IsValid)
	assert.True(t, *got.IsValid)
}

func TestGetRegistration_NotFoundIsRecognisedAsNotFound(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusNotFound,
		`{"message":"Client registration not found","typeKey":"RegistrationNotFoundException"}`, &seen)
	id := uuid.MustParse(oauthAppRegistrationTestID)

	_, err := c.GetRegistration(context.Background(), GetRegistrationArgs{RegistrationId: &id})
	require.Error(t, err)
	assert.True(t, utils.ResponseWasNotFound(err), "a 404 must be recognised as not found: %v", err)
}

func TestGetRegistration_RequiresTheID(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusOK, "{}", &seen)
	_, err := c.GetRegistration(context.Background(), GetRegistrationArgs{})
	require.Error(t, err)
	assert.Empty(t, seen.method)
}

func TestDeleteRegistration_DeletesByID(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusNoContent, "", &seen)
	id := uuid.MustParse(oauthAppRegistrationTestID)

	require.NoError(t, c.DeleteRegistration(context.Background(), DeleteRegistrationArgs{RegistrationId: &id}))

	assert.Equal(t, http.MethodDelete, seen.method)
	assert.Equal(t, "/_apis/DelegatedAuth/Registration/"+oauthAppRegistrationTestID, seen.path)
}

func TestDeleteRegistration_ServerErrorIsReturned(t *testing.T) {
	var seen oauthAppRegistrationTestRequest
	c := oauthAppRegistrationTestClient(t, http.StatusForbidden, `{"message":"denied"}`, &seen)
	id := uuid.MustParse(oauthAppRegistrationTestID)
	require.Error(t, c.DeleteRegistration(context.Background(), DeleteRegistrationArgs{RegistrationId: &id}))
}

func TestBaseURLForOrganization(t *testing.T) {
	cases := map[string]string{
		"https://dev.azure.com/Contoso":      "https://vssps.dev.azure.com/contoso",
		"https://dev.azure.com/contoso/":     "https://vssps.dev.azure.com/contoso",
		"https://contoso.visualstudio.com":   "https://contoso.vssps.visualstudio.com",
		"https://tfs.fabrikam.example/tfs/c": "https://tfs.fabrikam.example/tfs/c",
	}
	for in, want := range cases {
		assert.Equal(t, want, BaseURLForOrganization(in), in)
	}
}
