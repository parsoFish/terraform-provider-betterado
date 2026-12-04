//go:build all || resource_agent

package agentcapabilities

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const locationsBody = `{"count":1,"value":[{"id":"30ba3ada-fedf-4da8-bbb5-dacf2f82e176","area":"distributedtask","resourceName":"usercapabilities","routeTemplate":"_apis/{area}/pools/{poolId}/agents/{agentId}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`

// newTestClient serves the location document and answers the capabilities PUT
// with status and body; seen receives the method, path, api-version and body of that request.
func newTestClient(t *testing.T, status int, body string, seen *seenRequest) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(locationsBody))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		*seen = seenRequest{method: r.Method, path: r.URL.Path, accept: r.Header.Get("Accept"), body: string(raw)}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

type seenRequest struct{ method, path, accept, body string }

func TestUserCapabilitiesClient_PutsTheWholeMap(t *testing.T) {
	var seen seenRequest
	c := newTestClient(t, http.StatusOK, `{"id":7,"name":"a","userCapabilities":{"team":"blue"}}`, &seen)

	got, err := c.UpdateUserCapabilities(context.Background(), 12, 7, map[string]string{"team": "blue"})
	require.NoError(t, err)

	assert.Equal(t, http.MethodPut, seen.method)
	assert.Equal(t, "/_apis/distributedtask/pools/12/agents/7/usercapabilities", seen.path)
	assert.Contains(t, seen.accept, "api-version=7.1-preview.1")
	var sent map[string]string
	require.NoError(t, json.Unmarshal([]byte(seen.body), &sent))
	assert.Equal(t, map[string]string{"team": "blue"}, sent)
	assert.Equal(t, "blue", (*got.UserCapabilities)["team"])
}

func TestUserCapabilitiesClient_NilMapClearsCapabilities(t *testing.T) {
	var seen seenRequest
	c := newTestClient(t, http.StatusOK, `{"id":7}`, &seen)

	_, err := c.UpdateUserCapabilities(context.Background(), 12, 7, nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, seen.body, "an empty map, never JSON null")
}

func TestUserCapabilitiesClient_ServerErrorIsReturned(t *testing.T) {
	var seen seenRequest
	c := newTestClient(t, http.StatusNotFound, `{"message":"VS800000: no such agent"}`, &seen)

	got, err := c.UpdateUserCapabilities(context.Background(), 12, 7, map[string]string{})
	assert.Nil(t, got)
	require.Error(t, err)
}
