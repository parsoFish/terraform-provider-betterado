//go:build all || tokenrevocationrules

package tokenrevocationrules

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func tokenRevocationRulesTestClient(t *testing.T, status int, body string, got *http.Request) Client {
	t.Helper()
	return tokenRevocationRulesTestClientWithBody(t, status, body, got, nil)
}

// tokenRevocationRulesTestClientWithBody also keeps the request body.
func tokenRevocationRulesTestClientWithBody(t *testing.T, status int, body string, got *http.Request, sent *[]byte) Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_ = json.NewEncoder(w).Encode(map[string]any{"count": 2, "value": []map[string]any{{
				"id": locationID, "area": "TokenRevocation", "resourceName": "Rules",
				"routeTemplate": "_apis/{area}/{resource}/{ruleId}", "resourceVersion": 1,
				"minVersion": "3.1", "maxVersion": "7.2", "releasedVersion": "0.0",
			}, {
				"id": createLocationID, "area": "TokenAdmin", "resourceName": "RevocationRules",
				"routeTemplate": "_apis/{area}/{resource}", "resourceVersion": 1,
				"minVersion": "5.0", "maxVersion": "7.2", "releasedVersion": "7.1",
			}}})
			return
		}
		*got = *r.Clone(context.Background())
		if sent != nil {
			*sent, _ = io.ReadAll(r.Body)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return NewClient(&azuredevops.Connection{BaseUrl: server.URL, SuppressFedAuthRedirect: true})
}

func TestListRevocationRules_EmptyList(t *testing.T) {
	var got http.Request
	rules, err := tokenRevocationRulesTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, &got).ListRevocationRules(context.Background())
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Equal(t, http.MethodGet, got.Method)
	assert.Equal(t, "/_apis/TokenRevocation/Rules", got.URL.Path, "the optional rule id segment is left out of a list")
	assert.Contains(t, got.Header.Get("Accept"), "api-version=7.1-preview.1")
}

func TestListRevocationRules_DecodesRulesWithEitherIdentifierName(t *testing.T) {
	var got http.Request
	rules, err := tokenRevocationRulesTestClient(t, http.StatusOK, `{"count":3,"value":[
		{"ruleId":"rule-1","scopes":"vso.code vso.build","createdBefore":"2026-01-02T03:04:05Z"},
		{"id":42,"scopes":"vso.work"},
		{"scopes":null}]}`, &got).ListRevocationRules(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []Rule{
		{ID: "rule-1", Scopes: "vso.code vso.build", CreatedBefore: "2026-01-02T03:04:05Z"},
		{ID: "42", Scopes: "vso.work"},
		{},
	}, rules)
}

func TestListRevocationRules_RejectsAnUndecodableIdentifier(t *testing.T) {
	var got http.Request
	_, err := tokenRevocationRulesTestClient(t, http.StatusOK, `{"count":1,"value":[{"ruleId":{"nested":true}}]}`, &got).ListRevocationRules(context.Background())
	require.Error(t, err)
}

func TestListRevocationRules_ReturnsTheServiceError(t *testing.T) {
	var got http.Request
	_, err := tokenRevocationRulesTestClient(t, http.StatusForbidden, `{"message":"no access"}`, &got).ListRevocationRules(context.Background())
	require.Error(t, err)
}

func TestCreateRevocationRule_PostsTheScopesAndTheCutoff(t *testing.T) {
	var got http.Request
	var sent []byte
	cutoff := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	err := tokenRevocationRulesTestClientWithBody(t, http.StatusNoContent, ``, &got, &sent).
		CreateRevocationRule(context.Background(), NewRule{Scopes: "vso.code vso.build", CreatedBefore: &cutoff})
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, got.Method)
	assert.Equal(t, "/_apis/TokenAdmin/RevocationRules", got.URL.Path)
	assert.Contains(t, got.Header.Get("Accept"), "api-version=7.1-preview.1")
	assert.JSONEq(t, `{"scopes":"vso.code vso.build","createdBefore":"2026-01-02T03:04:05Z"}`, string(sent))
}

func TestCreateRevocationRule_LeavesTheCutoffOutWhenUnset(t *testing.T) {
	var got http.Request
	var sent []byte
	err := tokenRevocationRulesTestClientWithBody(t, http.StatusOK, ``, &got, &sent).
		CreateRevocationRule(context.Background(), NewRule{Scopes: "vso.work"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"scopes":"vso.work"}`, string(sent), "the service then uses the time of the call")
}

func TestCreateRevocationRule_RejectsEmptyScopesBeforeCallingTheService(t *testing.T) {
	var got http.Request
	err := tokenRevocationRulesTestClient(t, http.StatusOK, ``, &got).CreateRevocationRule(context.Background(), NewRule{Scopes: "  "})
	require.Error(t, err)
	assert.Empty(t, got.Method, "no request is sent")
}

func TestCreateRevocationRule_ReturnsTheServiceError(t *testing.T) {
	var got http.Request
	err := tokenRevocationRulesTestClient(t, http.StatusForbidden, `{"message":"no access"}`, &got).CreateRevocationRule(context.Background(), NewRule{Scopes: "vso.work"})
	require.Error(t, err)
}

func TestDeleteRevocationRule_SendsTheRuleIDInThePath(t *testing.T) {
	var got http.Request
	err := tokenRevocationRulesTestClient(t, http.StatusNoContent, ``, &got).DeleteRevocationRule(context.Background(), "rule-1")
	require.NoError(t, err)
	assert.Equal(t, http.MethodDelete, got.Method)
	assert.Equal(t, "/_apis/TokenRevocation/Rules/rule-1", got.URL.Path)
}

func TestDeleteRevocationRule_RejectsAnEmptyID(t *testing.T) {
	var got http.Request
	err := tokenRevocationRulesTestClient(t, http.StatusNoContent, ``, &got).DeleteRevocationRule(context.Background(), "")
	require.Error(t, err)
	assert.Empty(t, got.Method, "no request is sent: an empty id would address the whole collection")
}

func TestDeleteRevocationRule_ReturnsTheServiceError(t *testing.T) {
	var got http.Request
	err := tokenRevocationRulesTestClient(t, http.StatusNotFound, `{"message":"gone"}`, &got).DeleteRevocationRule(context.Background(), "rule-1")
	require.Error(t, err)
}

func TestUnavailableClient(t *testing.T) {
	_, err := UnavailableClient{}.ListRevocationRules(context.Background())
	assert.Error(t, err)
	assert.Error(t, UnavailableClient{}.CreateRevocationRule(context.Background(), NewRule{Scopes: "vso.work"}))
	assert.Error(t, UnavailableClient{}.DeleteRevocationRule(context.Background(), "rule-1"))
	boom := errors.New("no vssps host")
	assert.ErrorIs(t, UnavailableClient{Err: boom}.CreateRevocationRule(context.Background(), NewRule{}), boom)
	assert.ErrorIs(t, UnavailableClient{Err: boom}.DeleteRevocationRule(context.Background(), ""), boom)
}
