//go:build all || resource_release_definition_environment_template || data_release_definition_environment_template

package releaseenvtemplate

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const releaseEnvTemplateLocationsBody = `{"count":1,"value":[{"id":"6b03b696-824e-4479-8eb2-6644a51aba89","area":"Release","resourceName":"environmenttemplates","routeTemplate":"{project}/_apis/{area}/definitions/{resource}","resourceVersion":4,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`

type releaseEnvTemplateRecorded struct {
	method, path, query, body, accept string
}

// newReleaseEnvTemplateTestClient serves the location document and answers every
// other request with the given status and body, recording the last request.
func newReleaseEnvTemplateTestClient(t *testing.T, status int, reply string) (Client, *releaseEnvTemplateRecorded) {
	t.Helper()
	last := &releaseEnvTemplateRecorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(releaseEnvTemplateLocationsBody))
			return
		}
		body, _ := io.ReadAll(r.Body)
		*last = releaseEnvTemplateRecorded{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(body), accept: r.Header.Get("Accept")}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return &ClientImpl{Client: *azuredevops.NewClient(azuredevops.NewAnonymousConnection(srv.URL), srv.URL)}, last
}

func TestReleaseEnvTemplateClient_Create(t *testing.T) {
	id := uuid.New()
	c, last := newReleaseEnvTemplateTestClient(t, http.StatusOK, `{"id":"`+id.String()+`","name":"tpl","canDelete":true}`)
	project, name := "proj", "tpl"

	got, err := c.CreateTemplate(context.Background(), CreateTemplateArgs{
		Project:  &project,
		Template: &release.ReleaseDefinitionEnvironmentTemplate{Name: &name},
	})
	require.NoError(t, err)
	assert.Equal(t, id, *got.Id)
	assert.True(t, *got.CanDelete)
	assert.Equal(t, http.MethodPost, last.method)
	assert.Equal(t, "/proj/_apis/Release/definitions/environmenttemplates", last.path)
	assert.JSONEq(t, `{"name":"tpl"}`, last.body)
	assert.Contains(t, last.accept, "api-version=7.1-preview.4")
}

func TestReleaseEnvTemplateClient_GetSendsTemplateID(t *testing.T) {
	id := uuid.New()
	c, last := newReleaseEnvTemplateTestClient(t, http.StatusOK, `{"id":"`+id.String()+`","name":"tpl"}`)
	project := "proj"

	got, err := c.GetTemplate(context.Background(), GetTemplateArgs{Project: &project, TemplateID: &id})
	require.NoError(t, err)
	assert.Equal(t, "tpl", *got.Name)
	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "templateId="+id.String(), last.query)
}

func TestReleaseEnvTemplateClient_ListSendsIsDeletedOnlyWhenSet(t *testing.T) {
	c, last := newReleaseEnvTemplateTestClient(t, http.StatusOK, `{"count":1,"value":[{"id":"`+uuid.NewString()+`","name":"a"}]}`)
	project, deleted := "proj", true

	got, err := c.ListTemplates(context.Background(), ListTemplatesArgs{Project: &project})
	require.NoError(t, err)
	require.Len(t, *got, 1)
	assert.Equal(t, "", last.query)

	_, err = c.ListTemplates(context.Background(), ListTemplatesArgs{Project: &project, IsDeleted: &deleted})
	require.NoError(t, err)
	assert.Equal(t, "isDeleted=true", last.query)
}

func TestReleaseEnvTemplateClient_DeleteAndUndelete(t *testing.T) {
	id := uuid.New()
	c, last := newReleaseEnvTemplateTestClient(t, http.StatusOK, `{"id":"`+id.String()+`","name":"tpl","isDeleted":false}`)
	project := "proj"

	require.NoError(t, c.DeleteTemplate(context.Background(), DeleteTemplateArgs{Project: &project, TemplateID: &id}))
	assert.Equal(t, http.MethodDelete, last.method)
	assert.Equal(t, "templateId="+id.String(), last.query)

	got, err := c.UndeleteTemplate(context.Background(), UndeleteTemplateArgs{Project: &project, TemplateID: &id})
	require.NoError(t, err)
	assert.False(t, *got.IsDeleted)
	assert.Equal(t, http.MethodPatch, last.method)
	assert.Equal(t, "templateId="+id.String(), last.query)
}

func TestReleaseEnvTemplateClient_RejectsMissingArguments(t *testing.T) {
	c, _ := newReleaseEnvTemplateTestClient(t, http.StatusOK, `{}`)
	ctx := context.Background()
	project, empty := "proj", ""
	id, nilID := uuid.New(), uuid.Nil

	_, err := c.CreateTemplate(ctx, CreateTemplateArgs{Project: &project})
	assert.Error(t, err)
	_, err = c.CreateTemplate(ctx, CreateTemplateArgs{Project: &empty, Template: &release.ReleaseDefinitionEnvironmentTemplate{}})
	assert.Error(t, err)
	_, err = c.GetTemplate(ctx, GetTemplateArgs{Project: &project})
	assert.Error(t, err)
	_, err = c.GetTemplate(ctx, GetTemplateArgs{Project: &project, TemplateID: &nilID})
	assert.Error(t, err)
	_, err = c.GetTemplate(ctx, GetTemplateArgs{TemplateID: &id})
	assert.Error(t, err)
	_, err = c.ListTemplates(ctx, ListTemplatesArgs{})
	assert.Error(t, err)
	assert.Error(t, c.DeleteTemplate(ctx, DeleteTemplateArgs{Project: &project}))
	_, err = c.UndeleteTemplate(ctx, UndeleteTemplateArgs{Project: &project})
	assert.Error(t, err)
}
