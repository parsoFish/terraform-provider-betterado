//go:build all || oauthhostauthorization

package oauthhostauthorization

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	oauthHostAuthorizationClientTestHost         = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	oauthHostAuthorizationClientTestRegistration = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	oauthHostAuthorizationClientTestID           = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

// oauthHostAuthorizationClientTestServer answers every request with the status
// and body, and keeps the last request it saw.
func oauthHostAuthorizationClientTestServer(t *testing.T, status int, body string, got *http.Request) Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.Clone(context.Background())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	connection := &azuredevops.Connection{BaseUrl: server.URL, SuppressFedAuthRedirect: true}
	return NewClient(connection, connection)
}

func TestOAuthHostAuthorizationClient_HostIDReadsTheInstanceId(t *testing.T) {
	var got http.Request
	c := oauthHostAuthorizationClientTestServer(t, http.StatusOK, `{"instanceId":"`+oauthHostAuthorizationClientTestHost.String()+`"}`, &got)
	id, err := c.HostID(context.Background())
	require.NoError(t, err)
	assert.Equal(t, oauthHostAuthorizationClientTestHost, id)
	assert.Equal(t, http.MethodGet, got.Method)
	assert.Equal(t, "/_apis/connectionData", got.URL.Path)
}

func TestOAuthHostAuthorizationClient_HostIDRejectsAMissingInstanceId(t *testing.T) {
	var got http.Request
	_, err := oauthHostAuthorizationClientTestServer(t, http.StatusOK, `{"deploymentType":"hosted"}`, &got).HostID(context.Background())
	require.Error(t, err)
}

func TestOAuthHostAuthorizationClient_ListSendsTheHostIdAndDecodesTheCollection(t *testing.T) {
	var got http.Request
	body := `{"count":1,"value":[{"id":"` + oauthHostAuthorizationClientTestID.String() + `","hostId":"` + oauthHostAuthorizationClientTestHost.String() +
		`","registrationId":"` + oauthHostAuthorizationClientTestRegistration.String() + `","isValid":true}]}`
	items, err := oauthHostAuthorizationClientTestServer(t, http.StatusOK, body, &got).ListHostAuthorizations(context.Background(), oauthHostAuthorizationClientTestHost)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, oauthHostAuthorizationClientTestID, *items[0].Id)
	assert.Equal(t, oauthHostAuthorizationClientTestRegistration, *items[0].RegistrationId)
	assert.True(t, *items[0].IsValid)
	assert.Equal(t, http.MethodGet, got.Method)
	assert.Equal(t, "/_apis/DelegatedAuth/HostAuthorization", got.URL.Path)
	assert.Equal(t, oauthHostAuthorizationClientTestHost.String(), got.URL.Query().Get("hostId"))
	assert.Contains(t, got.Header.Get("Accept"), "api-version=7.1-preview.1")
}

func TestOAuthHostAuthorizationClient_ListOfNothingIsEmpty(t *testing.T) {
	var got http.Request
	items, err := oauthHostAuthorizationClientTestServer(t, http.StatusOK, `{"count":0,"value":[]}`, &got).ListHostAuthorizations(context.Background(), oauthHostAuthorizationClientTestHost)
	require.NoError(t, err)
	assert.Empty(t, items)
}

func TestOAuthHostAuthorizationClient_ListReturnsTheServiceError(t *testing.T) {
	var got http.Request
	_, err := oauthHostAuthorizationClientTestServer(t, http.StatusBadRequest, `{"message":"AccessDenied"}`, &got).ListHostAuthorizations(context.Background(), oauthHostAuthorizationClientTestHost)
	require.Error(t, err)
}

func TestOAuthHostAuthorizationClient_AuthorizePostsTheClientIdAndDecodesTheDecision(t *testing.T) {
	var got http.Request
	body := `{"hasError":false,"hostAuthorizationId":"` + oauthHostAuthorizationClientTestID.String() + `","registrationId":"` + oauthHostAuthorizationClientTestRegistration.String() + `"}`
	decision, err := oauthHostAuthorizationClientTestServer(t, http.StatusOK, body, &got).AuthorizeHost(context.Background(), oauthHostAuthorizationClientTestRegistration)
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, got.Method)
	assert.Equal(t, oauthHostAuthorizationClientTestRegistration.String(), got.URL.Query().Get("clientId"))
	assert.Equal(t, oauthHostAuthorizationClientTestID, *decision.HostAuthorizationId)
}

func TestOAuthHostAuthorizationClient_AuthorizeRejectsAnEmptyAnswer(t *testing.T) {
	var got http.Request
	_, err := oauthHostAuthorizationClientTestServer(t, http.StatusOK, ``, &got).AuthorizeHost(context.Background(), oauthHostAuthorizationClientTestRegistration)
	require.Error(t, err)
}

func TestOAuthHostAuthorizationClient_RevokeDeletesByClientId(t *testing.T) {
	var got http.Request
	require.NoError(t, oauthHostAuthorizationClientTestServer(t, http.StatusNoContent, ``, &got).RevokeHostAuthorization(context.Background(), oauthHostAuthorizationClientTestRegistration))
	assert.Equal(t, http.MethodDelete, got.Method)
	assert.Equal(t, oauthHostAuthorizationClientTestRegistration.String(), got.URL.Query().Get("clientId"))
}

func TestOAuthHostAuthorizationClient_NilIdsAreRefusedBeforeAnyRequest(t *testing.T) {
	var got http.Request
	c := oauthHostAuthorizationClientTestServer(t, http.StatusOK, `{}`, &got)
	_, err := c.ListHostAuthorizations(context.Background(), uuid.Nil)
	require.Error(t, err)
	_, err = c.AuthorizeHost(context.Background(), uuid.Nil)
	require.Error(t, err)
	require.Error(t, c.RevokeHostAuthorization(context.Background(), uuid.Nil))
	assert.Empty(t, got.Method, "no request was sent")
}

func TestOAuthHostAuthorizationClient_UnavailableClientAnswersEveryCall(t *testing.T) {
	u := UnavailableClient{}
	_, err := u.HostID(context.Background())
	require.Error(t, err)
	_, err = u.ListHostAuthorizations(context.Background(), oauthHostAuthorizationClientTestHost)
	require.Error(t, err)
	_, err = u.AuthorizeHost(context.Background(), oauthHostAuthorizationClientTestRegistration)
	require.Error(t, err)
	require.Error(t, u.RevokeHostAuthorization(context.Background(), oauthHostAuthorizationClientTestRegistration))
}
