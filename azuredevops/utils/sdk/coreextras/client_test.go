//go:build all || coreextras

package coreextras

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

const coreextrasLocationsBody = `{"count":1,"value":[{"id":"86fdef9d-7cf6-496e-8cc9-d1c6a682cd30","area":"ProjectSettings","resourceName":"Project","routeTemplate":"{project}/_apis/{area}/{resource}","resourceVersion":1,"minVersion":"5.0","maxVersion":"7.2","releasedVersion":"0.0"}]}`

func coreextrasTestClient(t *testing.T, status int, body string) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(coreextrasLocationsBody))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/my-project/_apis/ProjectSettings/Project"):
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func coreextrasStr(s string) *string { return &s }

func TestGetProjectSettings_ReadsTheAdminMessage(t *testing.T) {
	c := coreextrasTestClient(t, http.StatusOK, `{"adminMessage":"down at noon"}`)
	got, err := c.GetProjectSettings(context.Background(), &GetProjectSettingsArgs{Project: coreextrasStr("my-project")})
	require.NoError(t, err)
	require.NotNil(t, got.AdminMessage)
	assert.Equal(t, "down at noon", *got.AdminMessage)
}

func TestGetProjectSettings_ErrorsAreReturned(t *testing.T) {
	c := coreextrasTestClient(t, http.StatusNotFound, `{"message":"no such project"}`)
	_, err := c.GetProjectSettings(context.Background(), &GetProjectSettingsArgs{Project: coreextrasStr("my-project")})
	require.Error(t, err)
}

func TestGetProjectSettings_RequiresAProject(t *testing.T) {
	c := coreextrasTestClient(t, http.StatusOK, `{}`)
	_, err := c.GetProjectSettings(context.Background(), nil)
	require.Error(t, err)
	_, err = c.GetProjectSettings(context.Background(), &GetProjectSettingsArgs{})
	require.Error(t, err)
	_, err = c.GetProjectSettings(context.Background(), &GetProjectSettingsArgs{Project: coreextrasStr("")})
	require.Error(t, err)
}
