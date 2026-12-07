//go:build all || orgsettingsreads

package orgsettingsreads

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// orgSettingsReadsServer answers every GET with status and body and records
// the requests it received.
type orgSettingsReadsServer struct {
	mu       sync.Mutex
	requests []*http.Request
	conn     *azuredevops.Connection
}

func newOrgSettingsReadsServer(t *testing.T, status int, body string) *orgSettingsReadsServer {
	t.Helper()
	s := &orgSettingsReadsServer{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Clone(context.Background()))
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	s.conn = &azuredevops.Connection{BaseUrl: server.URL, SuppressFedAuthRedirect: true}
	return s
}

func (s *orgSettingsReadsServer) client() Client { return NewClient(s.conn, s.conn, s.conn) }

func (s *orgSettingsReadsServer) last(t *testing.T) *http.Request {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	require.NotEmpty(t, s.requests)
	return s.requests[len(s.requests)-1]
}

func TestOrgSettingsReads_ListAuditStreams(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusOK, `{"count":2,"value":[
		{"id":7,"consumerType":"Splunk","consumerInputs":{"SplunkUrl":"https://example.invalid","Token":"secret"},"displayName":"sink","status":"enabled","statusReason":"","createdTime":"2026-01-02T03:04:05Z","updatedTime":"2026-01-03T03:04:05Z"},
		{"id":8,"consumerType":"AzureEventHub","status":2}]}`)
	streams, err := s.client().ListAuditStreams(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []AuditStream{
		{ID: 7, ConsumerType: "Splunk", DisplayName: "sink", Status: "enabled", CreatedTime: "2026-01-02T03:04:05Z", UpdatedTime: "2026-01-03T03:04:05Z"},
		{ID: 8, ConsumerType: "AzureEventHub", Status: "disabledByUser"},
	}, streams)
	assert.Equal(t, "/_apis/audit/streams", s.last(t).URL.Path)
	assert.Equal(t, http.MethodGet, s.last(t).Method)
	assert.Contains(t, s.last(t).Header.Get("Accept"), "api-version=7.1-preview.1")
}

func TestOrgSettingsReads_ListAuditStreams_EmptyAndNull(t *testing.T) {
	for _, body := range []string{`{"count":0,"value":[]}`, `null`, ``} {
		s := newOrgSettingsReadsServer(t, http.StatusOK, body)
		streams, err := s.client().ListAuditStreams(context.Background())
		require.NoError(t, err, body)
		assert.NotNil(t, streams)
		assert.Empty(t, streams)
	}
}

func TestOrgSettingsReads_ListAuditStreams_Errors(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusForbidden, `{"message":"no"}`)
	_, err := s.client().ListAuditStreams(context.Background())
	require.Error(t, err)
	assert.True(t, HasStatus(err, http.StatusForbidden))

	s = newOrgSettingsReadsServer(t, http.StatusOK, `{"value":[{"id":"x"}]}`)
	_, err = s.client().ListAuditStreams(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audit stream")
}

func TestOrgSettingsReads_ListOAuthAppRegistrations_NeverCarriesTheSecret(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusOK, `{"count":1,"value":[{
		"registrationId":"11111111-1111-1111-1111-111111111111","registrationName":"Contoso Web",
		"registrationDescription":"d","registrationLocation":"https://contoso.example","organizationName":"Contoso",
		"redirectUris":["https://b.example/cb","https://a.example/cb"],"scopes":"vso.work vso.code","clientType":"confidential",
		"tenantIds":["22222222-2222-2222-2222-222222222222"],"identityId":"33333333-3333-3333-3333-333333333333",
		"isValid":true,"isWellKnown":false,"accessHash":"h","validFrom":"2026-01-02T03:04:05Z",
		"secretValidTo":"2027-01-02T03:04:05Z","secretVersionId":"44444444-4444-4444-4444-444444444444","secret":"hunter2"}]}`)
	registrations, err := s.client().ListOAuthAppRegistrations(context.Background())
	require.NoError(t, err)
	require.Len(t, registrations, 1)
	got := registrations[0]
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", got.RegistrationID)
	assert.Equal(t, "Contoso Web", got.RegistrationName)
	assert.Equal(t, []string{"https://a.example/cb", "https://b.example/cb"}, got.RedirectURIs)
	assert.Equal(t, []string{"22222222-2222-2222-2222-222222222222"}, got.TenantIDs)
	assert.True(t, got.IsValid)
	assert.False(t, got.IsWellKnown)
	assert.Equal(t, "2027-01-02T03:04:05Z", got.SecretValidTo)
	assert.NotContains(t, fmt.Sprintf("%+v", got), "hunter2")
	assert.Equal(t, "/_apis/DelegatedAuth/Registration", s.last(t).URL.Path)
	assert.Contains(t, s.last(t).Header.Get("Accept"), "api-version=7.1")
}

func TestOrgSettingsReads_ListOAuthAppRegistrations_Empty(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusOK, `{"count":0,"value":[]}`)
	registrations, err := s.client().ListOAuthAppRegistrations(context.Background())
	require.NoError(t, err)
	assert.NotNil(t, registrations)
	assert.Empty(t, registrations)
}

func TestOrgSettingsReads_GetEntraAppInfo(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusOK, `{"appId":"abc","tenantCount":3,"enabled":true,"nested":{"a":1},"none":null}`)
	info, err := s.client().GetEntraAppInfo(context.Background())
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.JSONEq(t, `{"appId":"abc","tenantCount":3,"enabled":true,"nested":{"a":1},"none":null}`, info.JSON)
	assert.Equal(t, map[string]string{"appId": "abc", "tenantCount": "3", "enabled": "true", "none": ""}, info.Properties)
	assert.Equal(t, "/_apis/DelegatedAuth/EntraAppInfo", s.last(t).URL.Path)
	assert.Contains(t, s.last(t).Header.Get("Accept"), "api-version=7.2-preview.1")
}

func TestOrgSettingsReads_GetEntraAppInfo_NoBodyAndNotFound(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusOK, ``)
	info, err := s.client().GetEntraAppInfo(context.Background())
	require.NoError(t, err)
	assert.Nil(t, info)

	s = newOrgSettingsReadsServer(t, http.StatusNotFound, `{"count":1,"value":{"Message":"No HTTP resource was found"}}`)
	_, err = s.client().GetEntraAppInfo(context.Background())
	require.Error(t, err)
	assert.True(t, HasStatus(err, http.StatusNotFound))
	assert.False(t, HasStatus(err, http.StatusBadRequest))
}

func TestOrgSettingsReads_PolicyInformation(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusOK, `{"name":"Policy.AllowAnonymousAccess","description":"d","moreInfoLink":"https://learn.example/x"}`)
	info, err := s.client().GetOrganizationPolicyInformation(context.Background(), "Policy.AllowAnonymousAccess")
	require.NoError(t, err)
	assert.Equal(t, &PolicyInformation{Name: "Policy.AllowAnonymousAccess", Description: "d", MoreInfoLink: "https://learn.example/x"}, info)
	assert.Equal(t, "/_apis/OrganizationPolicy/PolicyInformation/Policy.AllowAnonymousAccess", s.last(t).URL.Path)
	assert.Contains(t, s.last(t).Header.Get("Accept"), "api-version=7.1-preview.1")

	empty := newOrgSettingsReadsServer(t, http.StatusOK, `{}`)
	info, err = empty.client().GetTenantPolicyInformation(context.Background(), "Policy.X")
	require.NoError(t, err)
	assert.Equal(t, "Policy.X", info.Name, "the name asked for stands in when the answer carries none")
	assert.Equal(t, "/_apis/TenantPolicy/PolicyInformation/Policy.X", empty.last(t).URL.Path)
}

func TestOrgSettingsReads_PolicyInformation_UnknownNameIsADescriptionlessAnswer(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusOK, `{"name":"Nope"}`)
	info, err := s.client().GetOrganizationPolicyInformation(context.Background(), "Nope")
	require.NoError(t, err)
	assert.Equal(t, &PolicyInformation{Name: "Nope"}, info)
}

func TestOrgSettingsReads_PolicyInformation_EscapesTheNameAndRejectsAnEmptyOne(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusOK, `{}`)
	_, err := s.client().GetOrganizationPolicyInformation(context.Background(), "a/b c")
	require.NoError(t, err)
	assert.Equal(t, "/_apis/OrganizationPolicy/PolicyInformation/a%2Fb%20c", s.last(t).URL.EscapedPath())

	_, err = s.client().GetTenantPolicyInformation(context.Background(), "  ")
	require.Error(t, err)
}

func TestOrgSettingsReads_TenantPolicyInformation_BadRequestKeepsTheMessage(t *testing.T) {
	s := newOrgSettingsReadsServer(t, http.StatusBadRequest, `{"$id":"1","message":"Tenant Policy X does not exsits.","typeKey":"TenantPolicyBadRequestException"}`)
	_, err := s.client().GetTenantPolicyInformation(context.Background(), "X")
	require.Error(t, err)
	assert.True(t, HasStatus(err, http.StatusBadRequest))
	assert.Contains(t, err.Error(), "does not exsits")
}

func TestOrgSettingsReads_UnavailableClient(t *testing.T) {
	boom := errors.New("no such host")
	c := UnavailableClient{Err: boom}
	ctx := context.Background()
	_, err := c.ListAuditStreams(ctx)
	assert.ErrorIs(t, err, boom)
	_, err = c.ListOAuthAppRegistrations(ctx)
	assert.ErrorIs(t, err, boom)
	_, err = c.GetEntraAppInfo(ctx)
	assert.ErrorIs(t, err, boom)
	_, err = c.GetOrganizationPolicyInformation(ctx, "x")
	assert.ErrorIs(t, err, boom)
	_, err = c.GetTenantPolicyInformation(ctx, "x")
	assert.ErrorIs(t, err, boom)
	_, err = UnavailableClient{}.ListAuditStreams(ctx)
	assert.Error(t, err)
}
