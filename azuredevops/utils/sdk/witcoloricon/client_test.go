//go:build all || witcoloricon

package witcoloricon

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	witColorIconProject = "demo"

	witColorIconLocations = `{"count":3,"value":[
	  {"id":"f0f8dc62-3975-48ce-8051-f636b68b52e3","area":"wit","resourceName":"workItemTypeColorAndIcon","routeTemplate":"_apis/{area}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"},
	  {"id":"958fde80-115e-43fb-bd65-749c48057faf","area":"wit","resourceName":"workitemTypeColor","routeTemplate":"_apis/work/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"},
	  {"id":"0b83df8a-3496-4ddb-ba44-63634f4cda61","area":"wit","resourceName":"workitemStateColor","routeTemplate":"_apis/work/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"}
	]}`

	witColorIconIconsBody  = `{"count":1,"value":[{"key":"Demo","value":[{"workItemTypeName":"Bug","color":"CC293D","icon":"icon_insect"}]}]}`
	witColorIconColorsBody = `{"count":1,"value":[{"key":"demo","value":[{"workItemTypeName":"Bug","primaryColor":"CC293D","secondaryColor":"AA293D"}]}]}`
	witColorIconStatesBody = `{"count":1,"value":[{"projectName":"demo","workItemTypeStateColors":[{"workItemTypeName":"Bug","stateColors":[{"name":"New","color":"b2b2b2","category":"Proposed"}]}]}]}`
)

// witColorIconServer serves the location document and one fixed answer per
// route; lastBody and lastAccept record the last lookup request.
func witColorIconServer(t *testing.T, status int, iconsBody, colorsBody, statesBody string, lastBody, lastAccept *string) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(witColorIconLocations))
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "the requested resource does not support http method "+r.Method, http.StatusMethodNotAllowed)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		if lastBody != nil {
			*lastBody = string(raw)
		}
		if lastAccept != nil {
			*lastAccept = r.Header.Get("Accept")
		}
		w.WriteHeader(status)
		switch {
		case strings.HasSuffix(r.URL.Path, "/wit/workItemTypeColorAndIcon"):
			_, _ = w.Write([]byte(iconsBody))
		case strings.HasSuffix(r.URL.Path, "/work/workitemTypeColor"):
			_, _ = w.Write([]byte(colorsBody))
		case strings.HasSuffix(r.URL.Path, "/work/workitemStateColor"):
			_, _ = w.Write([]byte(statesBody))
		default:
			http.Error(w, "unexpected "+r.URL.Path, http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func witColorIconArgs() *ProjectArgs {
	name := witColorIconProject
	return &ProjectArgs{ProjectName: &name}
}

func TestWitColorIcon_PostsProjectNameListWithPreviewVersion(t *testing.T) {
	var body, accept string
	c := witColorIconServer(t, http.StatusOK, witColorIconIconsBody, witColorIconColorsBody, witColorIconStatesBody, &body, &accept)

	_, err := c.GetWorkItemTypeColorAndIcons(context.Background(), witColorIconArgs())
	require.NoError(t, err)
	assert.JSONEq(t, `["demo"]`, body)
	assert.Contains(t, accept, "7.1-preview.1")
}

func TestWitColorIcon_ReadsIconsColorsAndStates(t *testing.T) {
	c := witColorIconServer(t, http.StatusOK, witColorIconIconsBody, witColorIconColorsBody, witColorIconStatesBody, nil, nil)
	ctx := context.Background()

	icons, err := c.GetWorkItemTypeColorAndIcons(ctx, witColorIconArgs())
	require.NoError(t, err)
	require.Len(t, *icons, 1, "the key is matched ignoring case")
	assert.Equal(t, "icon_insect", *(*icons)[0].Icon)
	assert.Equal(t, "CC293D", *(*icons)[0].Color)

	colors, err := c.GetWorkItemTypeColors(ctx, witColorIconArgs())
	require.NoError(t, err)
	require.Len(t, *colors, 1)
	assert.Equal(t, "AA293D", *(*colors)[0].SecondaryColor)

	states, err := c.GetWorkItemStateColors(ctx, witColorIconArgs())
	require.NoError(t, err)
	require.NotNil(t, states.WorkItemTypeStateColors)
	require.Len(t, *states.WorkItemTypeStateColors, 1)
	assert.Equal(t, "Proposed", *(*(*states.WorkItemTypeStateColors)[0].StateColors)[0].Category)
}

func TestWitColorIcon_NoEntryForTheProjectIsAnError(t *testing.T) {
	other := `{"count":1,"value":[{"key":"other","value":[]}]}`
	otherStates := `{"count":1,"value":[{"projectName":"other"}]}`
	c := witColorIconServer(t, http.StatusOK, other, other, otherStates, nil, nil)
	ctx := context.Background()

	_, err := c.GetWorkItemTypeColorAndIcons(ctx, witColorIconArgs())
	assert.ErrorIs(t, err, ErrProjectNotInResponse)
	_, err = c.GetWorkItemTypeColors(ctx, witColorIconArgs())
	assert.ErrorIs(t, err, ErrProjectNotInResponse)
	_, err = c.GetWorkItemStateColors(ctx, witColorIconArgs())
	assert.ErrorIs(t, err, ErrProjectNotInResponse)
}

func TestWitColorIcon_ServiceErrorIsReturned(t *testing.T) {
	body := `{"message":"TF200016: The following project does not exist: demo."}`
	c := witColorIconServer(t, http.StatusNotFound, body, body, body, nil, nil)

	_, err := c.GetWorkItemTypeColorAndIcons(context.Background(), witColorIconArgs())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "TF200016")
}

func TestWitColorIcon_RejectsMissingProjectName(t *testing.T) {
	c := witColorIconServer(t, http.StatusOK, witColorIconIconsBody, witColorIconColorsBody, witColorIconStatesBody, nil, nil)
	ctx := context.Background()
	blank := "  "

	for name, args := range map[string]*ProjectArgs{"nil args": nil, "nil name": {}, "blank name": {ProjectName: &blank}} {
		t.Run(name, func(t *testing.T) {
			_, err := c.GetWorkItemTypeColorAndIcons(ctx, args)
			assert.Error(t, err)
			_, err = c.GetWorkItemTypeColors(ctx, args)
			assert.Error(t, err)
			_, err = c.GetWorkItemStateColors(ctx, args)
			assert.Error(t, err)
		})
	}
}
