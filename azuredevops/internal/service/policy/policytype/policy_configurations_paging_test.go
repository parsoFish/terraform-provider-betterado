//go:build all || policytype

package policytype

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const policyTypePagingLocations = `{"count":1,"value":[{"id":"dad91cbe-d183-45f8-9c6e-9c1164472121","area":"policy","resourceName":"configurations","routeTemplate":"{project}/_apis/{area}/{resource}/{configurationId}","resourceVersion":1,"minVersion":"2.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`

// TestUnitPolicyConfigurations_SDKSendsTopAndContinuationToken proves the
// forked SDK puts the paging arguments on the wire and reads the next token
// from the response header.
func TestUnitPolicyConfigurations_SDKSendsTopAndContinuationToken(t *testing.T) {
	var seen url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(policyTypePagingLocations))
			return
		}
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/proj/_apis/policy/configurations") {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
			return
		}
		seen = r.URL.Query()
		w.Header().Set(azuredevops.HeaderKeyContinuationToken, "next-page")
		_, _ = w.Write([]byte(`{"count":1,"value":[{"id":5}]}`))
	}))
	t.Cleanup(srv.Close)

	c := &policy.ClientImpl{Client: *azuredevops.NewClient(azuredevops.NewAnonymousConnection(srv.URL), srv.URL)}
	project, top, token := "proj", 5, "abc"
	got, err := c.GetPolicyConfigurations(context.Background(), policy.GetPolicyConfigurationsArgs{
		Project: &project, Top: &top, ContinuationToken: &token,
	})
	require.NoError(t, err)
	assert.Equal(t, "5", seen.Get("$top"))
	assert.Equal(t, "abc", seen.Get("continuationToken"))
	assert.Equal(t, "next-page", got.ContinuationToken)
	require.Len(t, got.Value, 1)
}
