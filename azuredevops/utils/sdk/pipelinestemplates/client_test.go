//go:build all || pipelinestemplates

package pipelinestemplates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pipelineTemplatesLocationsBody = `{"count":1,"value":[{"id":"63ea8f13-b563-4be7-bc31-3a96eda27220","area":"pipelines","resourceName":"recommendedtemplates","routeTemplate":"{project}/_apis/{area}/Templates/{resource}","resourceVersion":1,"minVersion":"5.1","maxVersion":"7.2","releasedVersion":"7.1"}]}`

// pipelineTemplatesTestClient serves the resource-location document and the given templates body, and
// reports the query the templates route was called with.
func pipelineTemplatesTestClient(t *testing.T, status int, body string, gotQuery *string) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(pipelineTemplatesLocationsBody))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/Contoso%20Web/_apis/pipelines/Templates/recommendedtemplates"),
			r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/Contoso Web/_apis/pipelines/Templates/recommendedtemplates"):
			*gotQuery = r.URL.RawQuery
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClient(azuredevops.NewAnonymousConnection(srv.URL))
}

func pipelineTemplatesString(s string) *string { return &s }

func TestGetRecommendedTemplates_ParsesElementsAndKeepsThemWhole(t *testing.T) {
	var query string
	c := pipelineTemplatesTestClient(t, http.StatusOK, `{"count":3,"value":[
	  {"id":"nodejs","name":"Node.js","description":"Build","extra":{"a":1}},
	  {"id":7,"name":null},
	  {}
	]}`, &query)
	connection := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	got, err := c.GetRecommendedTemplates(context.Background(), GetRecommendedTemplatesArgs{
		Project:             pipelineTemplatesString("Contoso Web"),
		RepositoryType:      pipelineTemplatesString("GitHub"),
		RepositoryID:        pipelineTemplatesString("contoso/web"),
		Branch:              pipelineTemplatesString("main"),
		ServiceConnectionID: &connection,
	})
	require.NoError(t, err)
	assert.Contains(t, query, "repositoryType=GitHub")
	assert.Contains(t, query, "repositoryId=contoso%2Fweb")
	assert.Contains(t, query, "branch=main")
	assert.Contains(t, query, "serviceConnectionId=11111111-2222-3333-4444-555555555555")

	require.Len(t, *got, 3)
	first := (*got)[0]
	assert.Equal(t, "nodejs", *first.ID)
	assert.Equal(t, "Node.js", *first.Name)
	assert.JSONEq(t, `{"id":"nodejs","name":"Node.js","description":"Build","extra":{"a":1}}`, first.JSON)
	// A non-string id and a null name are not strings: left unset, the element still kept.
	second := (*got)[1]
	assert.Nil(t, second.ID)
	assert.Nil(t, second.Name)
	assert.JSONEq(t, `{"id":7,"name":null}`, second.JSON)
	assert.Nil(t, (*got)[2].ID)
}

func TestGetRecommendedTemplates_OmitsUnsetQueryParameters(t *testing.T) {
	var query string
	c := pipelineTemplatesTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, &query)
	got, err := c.GetRecommendedTemplates(context.Background(), GetRecommendedTemplatesArgs{Project: pipelineTemplatesString("Contoso Web")})
	require.NoError(t, err)
	assert.Empty(t, query)
	require.NotNil(t, got)
	assert.Empty(t, *got)
}

func TestGetRecommendedTemplates_RequiresProject(t *testing.T) {
	var query string
	c := pipelineTemplatesTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, &query)
	_, err := c.GetRecommendedTemplates(context.Background(), GetRecommendedTemplatesArgs{})
	assert.Error(t, err)
}

func TestGetRecommendedTemplates_ServiceErrorIsReturned(t *testing.T) {
	var query string
	c := pipelineTemplatesTestClient(t, http.StatusNotFound, `{"message":"not found"}`, &query)
	got, err := c.GetRecommendedTemplates(context.Background(), GetRecommendedTemplatesArgs{Project: pipelineTemplatesString("Contoso Web")})
	assert.Error(t, err)
	assert.Nil(t, got)
}

// An organisation that does not serve the route answers an HTML 404 page; the error says so.
func TestGetRecommendedTemplates_HTMLPageIsErrNotServed(t *testing.T) {
	var query string
	c := pipelineTemplatesTestClient(t, http.StatusNotFound, "\ufeff<!DOCTYPE html >\n<html><title>404 - Page not found</title></html>", &query)
	got, err := c.GetRecommendedTemplates(context.Background(), GetRecommendedTemplatesArgs{Project: pipelineTemplatesString("Contoso Web")})
	assert.ErrorIs(t, err, ErrNotServed)
	assert.Nil(t, got)
}

func TestGetRecommendedTemplates_ElementThatIsNotAnObjectIsAnError(t *testing.T) {
	var query string
	c := pipelineTemplatesTestClient(t, http.StatusOK, `{"count":1,"value":["text"]}`, &query)
	_, err := c.GetRecommendedTemplates(context.Background(), GetRecommendedTemplatesArgs{Project: pipelineTemplatesString("Contoso Web")})
	assert.Error(t, err)
}
