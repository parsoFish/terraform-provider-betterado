//go:build all || release

package releasesettings

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	releaseSettingsTestBody      = `{"retentionSettings":{"defaultEnvironmentRetentionPolicy":{"daysToKeep":30,"releasesToKeep":3,"retainBuild":true},"maximumEnvironmentRetentionPolicy":{"daysToKeep":365,"releasesToKeep":25,"retainBuild":true},"daysToKeepDeletedReleases":14},"complianceSettings":{"checkForCredentialsAndOtherSecrets":false}}`
	releaseSettingsTestLocations = `{"count":1,"value":[{"id":"c63c3718-7cfd-41e0-b89b-81c1ca143437","area":"Release","resourceName":"releasesettings","routeTemplate":"{project}/_apis/{area}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`
)

// releaseSettingsTestClient serves the location document and the settings
// route, and records the body of the last write.
func releaseSettingsTestClient(t *testing.T, status int, written *string) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodOptions:
			_, _ = w.Write([]byte(releaseSettingsTestLocations))
		case strings.HasSuffix(r.URL.Path, "/proj/_apis/Release/releasesettings"):
			if r.Method == http.MethodPut {
				b, _ := io.ReadAll(r.Body)
				*written = string(b)
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(releaseSettingsTestBody))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return &ClientImpl{Client: *azuredevops.NewAnonymousConnection(srv.URL).GetClientByUrl(srv.URL)}
}

func TestReleaseSettingsClient_Get(t *testing.T) {
	c := releaseSettingsTestClient(t, http.StatusOK, nil)
	project := "proj"
	got, err := c.GetReleaseSettings(context.Background(), GetReleaseSettingsArgs{Project: &project})
	require.NoError(t, err)
	require.NotNil(t, got.RetentionSettings)
	assert.Equal(t, 14, *got.RetentionSettings.DaysToKeepDeletedReleases)
	assert.Equal(t, 365, *got.RetentionSettings.MaximumEnvironmentRetentionPolicy.DaysToKeep)
	assert.False(t, *got.ComplianceSettings.CheckForCredentialsAndOtherSecrets)
}

func TestReleaseSettingsClient_Update(t *testing.T) {
	var written string
	c := releaseSettingsTestClient(t, http.StatusOK, &written)
	project, days, scan := "proj", 9, true
	in := &release.ReleaseSettings{
		RetentionSettings:  &release.RetentionSettings{DaysToKeepDeletedReleases: &days},
		ComplianceSettings: &release.ComplianceSettings{CheckForCredentialsAndOtherSecrets: &scan},
	}
	got, err := c.UpdateReleaseSettings(context.Background(), UpdateReleaseSettingsArgs{Project: &project, ReleaseSettings: in})
	require.NoError(t, err)
	assert.Equal(t, 14, *got.RetentionSettings.DaysToKeepDeletedReleases, "the answer to the write is returned as is")

	var sent map[string]map[string]any
	require.NoError(t, json.Unmarshal([]byte(written), &sent))
	assert.EqualValues(t, 9, sent["retentionSettings"]["daysToKeepDeletedReleases"])
	assert.Equal(t, true, sent["complianceSettings"]["checkForCredentialsAndOtherSecrets"])
}

func TestReleaseSettingsClient_ServiceErrorIsReturned(t *testing.T) {
	c := releaseSettingsTestClient(t, http.StatusInternalServerError, nil)
	project := "proj"
	_, err := c.GetReleaseSettings(context.Background(), GetReleaseSettingsArgs{Project: &project})
	require.Error(t, err)
}

func TestReleaseSettingsClient_RejectsMissingArguments(t *testing.T) {
	c := releaseSettingsTestClient(t, http.StatusOK, nil)
	empty, project := "", "proj"
	for name, project := range map[string]*string{"nil project": nil, "empty project": &empty} {
		t.Run(name, func(t *testing.T) {
			_, err := c.GetReleaseSettings(context.Background(), GetReleaseSettingsArgs{Project: project})
			var argErr *azuredevops.ArgumentNilOrEmptyError
			assert.True(t, errors.As(err, &argErr), "got %v", err)
		})
	}
	_, err := c.UpdateReleaseSettings(context.Background(), UpdateReleaseSettingsArgs{Project: &project})
	var nilErr *azuredevops.ArgumentNilError
	assert.True(t, errors.As(err, &nilErr), "got %v", err)
}
