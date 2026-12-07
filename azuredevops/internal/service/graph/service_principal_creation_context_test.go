//go:build all || graph

package graph

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	servicePrincipalCreationLocationsBody = `{"count":1,"value":[{"id":"e1dbb0ae-49cb-4532-95a1-86cd89cfcab4","area":"graph","resourceName":"serviceprincipals","routeTemplate":"_apis/{area}/{resource}/{descriptor}","resourceVersion":1,"minVersion":"7.1","maxVersion":"7.2","releasedVersion":"0.0"}]}`
	servicePrincipalCreationResponse      = `{"descriptor":"aadsp.abc","subjectKind":"servicePrincipal","origin":"aad","originId":"d47d025a-ce2f-4a79-8618-e8862ade30dd","displayName":"sp"}`
)

// servicePrincipalCreationClient returns a graph client talking to a test server
// that records the body and query of every POST.
func servicePrincipalCreationClient(t *testing.T, gotBody *[]byte, gotQuery *string) graph.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(servicePrincipalCreationLocationsBody))
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/graph/serviceprincipals"):
			b, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			*gotBody = b
			*gotQuery = r.URL.RawQuery
			_, _ = w.Write([]byte(servicePrincipalCreationResponse))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	// graph.NewClient resolves the area through a locations lookup the test
	// server does not serve; build the client directly against the server.
	return &graph.ClientImpl{Client: *azuredevops.NewClient(azuredevops.NewAnonymousConnection(srv.URL), srv.URL)}
}

// CreateServicePrincipalArgs must carry the origin id: the previous argument
// type held only a storage key, so no request could name the Entra object.
func TestCreateServicePrincipal_SendsOriginIdInBody(t *testing.T) {
	var body []byte
	var query string
	c := servicePrincipalCreationClient(t, &body, &query)

	originId := "d47d025a-ce2f-4a79-8618-e8862ade30dd"
	storageKey := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	groups := []string{"vssgp.one", "vssgp.two"}
	sp, err := c.CreateServicePrincipal(context.Background(), graph.CreateServicePrincipalArgs{
		CreationContext: &graph.GraphServicePrincipalOriginIdCreationContext{
			OriginId:   &originId,
			StorageKey: &storageKey,
		},
		GroupDescriptors: &groups,
	})
	require.NoError(t, err)
	require.NotNil(t, sp.Descriptor)
	assert.Equal(t, "aadsp.abc", *sp.Descriptor)

	var sent map[string]any
	require.NoError(t, json.Unmarshal(body, &sent))
	assert.Equal(t, originId, sent["originId"])
	assert.Equal(t, storageKey.String(), sent["storageKey"])
	assert.Contains(t, query, "groupDescriptors=vssgp.one%2Cvssgp.two")
}

func TestCreateServicePrincipal_NilCreationContextIsRejected(t *testing.T) {
	var body []byte
	var query string
	c := servicePrincipalCreationClient(t, &body, &query)

	_, err := c.CreateServicePrincipal(context.Background(), graph.CreateServicePrincipalArgs{})
	require.Error(t, err)
	assert.Empty(t, body, "no request may be sent without a creation context")
}
