//go:build all || tagging

package tagging

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const taggingLocationsBody = `{"count":1,"value":[{"id":"cf333e53-8825-4d68-8877-6eeb6bf98e2d","area":"Tagging","resourceName":"tags","routeTemplate":"_apis/{area}/scopes/{scopeId}/{resource}/{tagId}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"}]}`

type taggingRecorded struct {
	method, path, query, body, accept string
}

// newTaggingTestClient serves the location document and answers every other
// request with the given status and body, recording the last request.
func newTaggingTestClient(t *testing.T, status int, reply string) (Client, *taggingRecorded) {
	t.Helper()
	last := &taggingRecorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(taggingLocationsBody))
			return
		}
		body, _ := io.ReadAll(r.Body)
		*last = taggingRecorded{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(body), accept: r.Header.Get("Accept")}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), last
}

func TestTaggingClient_ListTags(t *testing.T) {
	scope, id := uuid.New(), uuid.New()
	c, last := newTaggingTestClient(t, http.StatusOK, `{"count":1,"value":[{"id":"`+id.String()+`","name":"a","active":false}]}`)

	tags, err := c.ListTags(context.Background(), scope, true)
	require.NoError(t, err)
	require.Len(t, tags, 1)
	assert.Equal(t, id, *tags[0].Id)
	assert.False(t, *tags[0].Active)
	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/_apis/Tagging/scopes/"+scope.String()+"/tags", last.path)
	assert.Equal(t, "includeInactive=true", last.query)
	assert.Contains(t, last.accept, "api-version=7.1-preview.1")

	_, err = c.ListTags(context.Background(), scope, false)
	require.NoError(t, err)
	assert.Equal(t, "", last.query)
}

func TestTaggingClient_CreateTagPostsTheName(t *testing.T) {
	scope, id := uuid.New(), uuid.New()
	c, last := newTaggingTestClient(t, http.StatusOK, `{"id":"`+id.String()+`","name":"made","active":true}`)

	tag, err := c.CreateTag(context.Background(), scope, "made")
	require.NoError(t, err)
	assert.Equal(t, id, *tag.Id)
	assert.Equal(t, "made", *tag.Name)
	assert.Equal(t, http.MethodPost, last.method)
	assert.JSONEq(t, `{"name":"made"}`, last.body)
}

func TestTaggingClient_UpdateTagSendsOnlyWhatIsSet(t *testing.T) {
	scope, id := uuid.New(), uuid.New()
	c, last := newTaggingTestClient(t, http.StatusOK, `{"id":"`+id.String()+`","name":"n","active":false}`)

	inactive := false
	_, err := c.UpdateTag(context.Background(), scope, id, nil, &inactive)
	require.NoError(t, err)
	assert.Equal(t, http.MethodPatch, last.method)
	assert.Equal(t, "/_apis/Tagging/scopes/"+scope.String()+"/tags/"+id.String(), last.path)
	assert.JSONEq(t, `{"active":false}`, last.body)

	name := "renamed"
	_, err = c.UpdateTag(context.Background(), scope, id, &name, nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"renamed"}`, last.body)
}

func TestTaggingClient_DeleteTag(t *testing.T) {
	scope, id := uuid.New(), uuid.New()
	c, last := newTaggingTestClient(t, http.StatusNoContent, ``)

	require.NoError(t, c.DeleteTag(context.Background(), scope, id))
	assert.Equal(t, http.MethodDelete, last.method)
	assert.Equal(t, "/_apis/Tagging/scopes/"+scope.String()+"/tags/"+id.String(), last.path)
}

func TestTaggingClient_GetTagNotFoundIsDetectable(t *testing.T) {
	c, _ := newTaggingTestClient(t, http.StatusNotFound, `{"message":"no such tag","typeKey":"TagNotFoundException"}`)

	_, err := c.GetTag(context.Background(), uuid.New(), uuid.New())
	require.Error(t, err)
	assert.True(t, utils.ResponseWasNotFound(err), "a 404 must be detectable: %v", err)
}

func TestTaggingClient_OtherErrorsAreNotNotFound(t *testing.T) {
	c, _ := newTaggingTestClient(t, http.StatusBadRequest, `{"message":"bad"}`)

	_, err := c.CreateTag(context.Background(), uuid.New(), "x")
	require.Error(t, err)
	assert.False(t, utils.ResponseWasNotFound(err))
	assert.False(t, utils.ResponseWasNotFound(nil))
}
