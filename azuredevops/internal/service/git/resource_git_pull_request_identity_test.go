//go:build all || git

package git

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGitPullRequestCurrentIdentityID(t *testing.T) {
	serve := func(status int, body string) *client.AggregatedClient {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/_apis/connectionData", r.URL.Path)
			assert.Equal(t, "Basic secret", r.Header.Get("Authorization"))
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return &client.AggregatedClient{OrganizationURL: srv.URL + "/", BasicAuth: "Basic secret"}
	}

	id, err := gitPullRequestCurrentIdentityID(context.Background(), serve(http.StatusOK, `{"authenticatedUser":{"id":"abc"}}`))
	require.NoError(t, err)
	assert.Equal(t, "abc", id)

	for name, c := range map[string]*client.AggregatedClient{
		"service error":    serve(http.StatusUnauthorized, `{}`),
		"no user":          serve(http.StatusOK, `{}`),
		"not json":         serve(http.StatusOK, `nope`),
		"no credentials":   {OrganizationURL: "https://example.test"},
		"no organization":  {BasicAuth: "Basic x"},
		"no client at all": nil,
		"unreachable":      {OrganizationURL: "http://127.0.0.1:1", BasicAuth: "Basic x"},
	} {
		_, err := gitPullRequestCurrentIdentityID(context.Background(), c)
		assert.Error(t, err, name)
	}
}
