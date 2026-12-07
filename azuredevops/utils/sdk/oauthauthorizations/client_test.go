//go:build all || oauthauthorizations

package oauthauthorizations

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

func oauthAuthorizationsTestClient(t *testing.T, status int, body string, got *http.Request) Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.Clone(context.Background())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return NewClientWithBaseURL(&azuredevops.Connection{SuppressFedAuthRedirect: true}, server.URL)
}

func TestListAuthorizations_EmptyList(t *testing.T) {
	var got http.Request
	user := uuid.New()
	found, err := oauthAuthorizationsTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, &got).ListAuthorizations(context.Background(), user)
	require.NoError(t, err)
	assert.Empty(t, found)
	assert.Equal(t, http.MethodGet, got.Method)
	assert.Equal(t, "/_apis/DelegatedAuth/Authorizations/"+user.String(), got.URL.Path)
	assert.Contains(t, got.Header.Get("Accept"), "api-version=7.1")
}

func TestListAuthorizations_DecodesEveryField(t *testing.T) {
	var got http.Request
	auth, reg, ident := uuid.New(), uuid.New(), uuid.New()
	body := `{"count":1,"value":[{"accessIssued":"2026-01-02T03:04:05Z","audience":"app.vstoken.visualstudio.com",
		"authorizationId":"` + auth.String() + `","identityId":"` + ident.String() + `","isAccessUsed":true,"isValid":true,
		"redirectUri":"https://app.contoso.example/callback","registrationId":"` + reg.String() + `",
		"scopes":"vso.code vso.build","source":"oauth","validFrom":"2026-01-02T03:04:05Z","validTo":"2027-01-02T03:04:05Z"}]}`
	found, err := oauthAuthorizationsTestClient(t, http.StatusOK, body, &got).ListAuthorizations(context.Background(), uuid.New())
	require.NoError(t, err)
	require.Len(t, found, 1)
	a := found[0]
	assert.Equal(t, auth, *a.AuthorizationId)
	assert.Equal(t, reg, *a.RegistrationId)
	assert.Equal(t, ident, *a.IdentityId)
	assert.Equal(t, "vso.code vso.build", *a.Scopes)
	assert.True(t, *a.IsValid)
	assert.True(t, *a.IsAccessUsed)
	assert.Equal(t, 2027, a.ValidTo.Time.Year())
}

func TestListAuthorizations_RejectsANilUser(t *testing.T) {
	var got http.Request
	_, err := oauthAuthorizationsTestClient(t, http.StatusOK, `{"value":[]}`, &got).ListAuthorizations(context.Background(), uuid.Nil)
	require.Error(t, err)
	assert.Empty(t, got.Method, "no request is sent for the nil user")
}

func TestListAuthorizations_ReturnsTheServiceError(t *testing.T) {
	var got http.Request
	_, err := oauthAuthorizationsTestClient(t, http.StatusForbidden, `{"message":"no access"}`, &got).ListAuthorizations(context.Background(), uuid.New())
	require.Error(t, err)
}

func TestListAuthorizations_RejectsAnUndecodableBody(t *testing.T) {
	var got http.Request
	_, err := oauthAuthorizationsTestClient(t, http.StatusOK, `{"count":1,"value":[{"isValid":"maybe"}]}`, &got).ListAuthorizations(context.Background(), uuid.New())
	require.Error(t, err)
}

func TestCurrentUserID(t *testing.T) {
	var got http.Request
	want := uuid.New()
	id, err := oauthAuthorizationsTestClient(t, http.StatusOK, `{"id":"`+want.String()+`","displayName":"x"}`, &got).CurrentUserID(context.Background())
	require.NoError(t, err)
	assert.Equal(t, want, id)
	assert.Equal(t, "/_apis/profile/profiles/me", got.URL.Path)
}

func TestCurrentUserID_RejectsAMissingOrMalformedID(t *testing.T) {
	for name, body := range map[string]string{"missing": `{}`, "malformed": `{"id":"me"}`, "empty": ``} {
		t.Run(name, func(t *testing.T) {
			var got http.Request
			_, err := oauthAuthorizationsTestClient(t, http.StatusOK, body, &got).CurrentUserID(context.Background())
			require.Error(t, err)
		})
	}
}

func TestUnavailableClient(t *testing.T) {
	_, err := UnavailableClient{}.ListAuthorizations(context.Background(), uuid.New())
	assert.Error(t, err)
	_, err = UnavailableClient{}.CurrentUserID(context.Background())
	assert.Error(t, err)
}
