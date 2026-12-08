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

func TestUnavailableClient(t *testing.T) {
	_, err := UnavailableClient{}.ListRevocationRules(context.Background())
	assert.Error(t, err)
	boom := errors.New("no vssps host")
	_, err = UnavailableClient{Err: boom}.ListRevocationRules(context.Background())
	assert.ErrorIs(t, err, boom)
}
