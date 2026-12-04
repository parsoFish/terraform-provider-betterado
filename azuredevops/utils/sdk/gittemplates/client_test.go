//go:build all || git

package gittemplates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	templatesLocationsBody = `{"count":1,"value":[{"id":"f88d498e-52c3-422a-a5f2-994f4265a25b","area":"git","resourceName":"templates","routeTemplate":"{project}/_apis/{area}/{resource}","resourceVersion":1,"minVersion":"3.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`
	templatesBody          = `{"count":2,"value":[{"name":"Go.gitignore","type":"gitignore"},{"name":"README.md","type":"readme"}]}`
)

func newTemplatesTestClient(t *testing.T, status int, body string) (Client, *string) {
	t.Helper()
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(templatesLocationsBody))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/_apis/git/templates"):
			gotPath = r.URL.Path
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), &gotPath
}

func TestGetTemplates_ReturnsCatalogue(t *testing.T) {
	c, path := newTemplatesTestClient(t, http.StatusOK, templatesBody)
	project := "proj"
	got, err := c.GetTemplates(context.Background(), GetTemplatesArgs{Project: &project})
	require.NoError(t, err)
	require.Len(t, *got, 2)
	assert.Equal(t, "Go.gitignore", *(*got)[0].Name)
	assert.Equal(t, "readme", *(*got)[1].Type)
	assert.Equal(t, "/proj/_apis/git/templates", *path)
}

func TestGetTemplates_RequiresProject(t *testing.T) {
	c, _ := newTemplatesTestClient(t, http.StatusOK, templatesBody)
	empty := ""
	for name, args := range map[string]GetTemplatesArgs{"nil": {}, "empty": {Project: &empty}} {
		t.Run(name, func(t *testing.T) {
			got, err := c.GetTemplates(context.Background(), args)
			assert.Nil(t, got)
			assert.Error(t, err)
		})
	}
}

func TestGetTemplates_ServerErrorIsReturned(t *testing.T) {
	c, _ := newTemplatesTestClient(t, http.StatusInternalServerError, `{"message":"boom"}`)
	project := "proj"
	_, err := c.GetTemplates(context.Background(), GetTemplatesArgs{Project: &project})
	assert.Error(t, err)
}
