//go:build all || filecontainers

package filecontainers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fileContainersTestClient(t *testing.T, status int, body string, got *http.Request) Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_ = json.NewEncoder(w).Encode(map[string]any{"count": 1, "value": []map[string]any{{
				"id": locationID, "area": "Container", "resourceName": "Containers",
				"routeTemplate": "_apis/resources/{resource}/{containerId}/{*itemPath}", "resourceVersion": 4,
				"minVersion": "1.0", "maxVersion": "7.2", "releasedVersion": "0.0",
			}}})
			return
		}
		*got = *r.Clone(context.Background())
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return NewClient(context.Background(), &azuredevops.Connection{BaseUrl: server.URL, SuppressFedAuthRedirect: true})
}

func TestListContainers_DecodesTheUntrackedSizeAndSendsTheFilters(t *testing.T) {
	var got http.Request
	containers, err := fileContainersTestClient(t, http.StatusOK, `{"count":2,"value":[
		{"id":63224673,"scopeIdentifier":"4a7e4b2d-be92-4d81-b013-c48bc2550724","artifactUri":"vstfs:///Build/Build/17","securityToken":"","name":"BUILD_17","size":-1,"createdBy":"88534ea0-4f5b-48e9-ac9e-a43421aa67a9","dateCreated":"2024-10-26T07:38:11.15Z","itemLocation":"https://x/1?metadata=True","contentLocation":"https://x/1/"},
		{"id":2,"name":"two","size":1024}]}`, &got).ListContainers(context.Background(), ListContainersArgs{Scope: "scope-1", ArtifactURIs: "vstfs:///Build/Build/17"})
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, got.Method)
	assert.Equal(t, "/_apis/resources/Containers", got.URL.Path)
	assert.Contains(t, got.Header.Get("Accept"), "api-version=7.1-preview.4")
	assert.Equal(t, "scope-1", got.URL.Query().Get("scope"))
	assert.Equal(t, "vstfs:///Build/Build/17", got.URL.Query().Get("artifactUris"))
	require.Len(t, containers, 2)
	assert.Equal(t, uint64(63224673), containers[0].ID)
	assert.Equal(t, "BUILD_17", *containers[0].Name)
	assert.Equal(t, int64(-1), *containers[0].Size)
	assert.Equal(t, int64(1024), *containers[1].Size)
}

func TestListContainers_EmptyFiltersAreNotSent(t *testing.T) {
	var got http.Request
	containers, err := fileContainersTestClient(t, http.StatusOK, `{"count":0,"value":[]}`, &got).ListContainers(context.Background(), ListContainersArgs{})
	require.NoError(t, err)
	assert.Empty(t, containers)
	assert.NotContains(t, got.URL.RawQuery, "scope")
	assert.NotContains(t, got.URL.RawQuery, "artifactUris")
}

func TestListItems_SendsTheRouteAndFlagsAndDecodesTheItems(t *testing.T) {
	var got http.Request
	items, err := fileContainersTestClient(t, http.StatusOK, `{"count":2,"value":[
		{"containerId":73469440,"scopeIdentifier":"s1","path":"attachments","itemType":"folder","status":"created","dateCreated":"2026-12-04T12:33:35.083Z","createdBy":"u1","contentId":""},
		{"containerId":73469440,"path":"attachments/note.md","itemType":"file","status":"created","fileLength":19,"fileEncoding":1,"fileType":1,"artifactId":105070671,
		 "blobMetadata":{"artifactId":105070671,"artifactHash":"B4E3","scopeIdentifier":"s1"}}]}`, &got).
		ListItems(context.Background(), ListItemsArgs{ContainerID: 73469440, Scope: "s1", ItemPath: "attachments", IsShallow: true, IncludeBlobMetadata: true})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/resources/Containers/73469440", got.URL.Path)
	q := got.URL.Query()
	assert.Equal(t, "s1", q.Get("scope"))
	assert.Equal(t, "attachments", q.Get("itemPath"))
	assert.Equal(t, "true", q.Get("isShallow"))
	assert.Equal(t, "true", q.Get("includeBlobMetadata"))
	require.Len(t, items, 2)
	assert.Equal(t, "folder", *items[0].ItemType)
	assert.Equal(t, int64(19), *items[1].FileLength)
	require.NotNil(t, items[1].BlobMetadata)
	assert.Equal(t, "B4E3", *items[1].BlobMetadata.ArtifactHash)
}

func TestListItems_ReturnsTheServiceError(t *testing.T) {
	var got http.Request
	_, err := fileContainersTestClient(t, http.StatusNotFound, `{"message":"The container 1 could not be found."}`, &got).ListItems(context.Background(), ListItemsArgs{ContainerID: 1})
	require.Error(t, err)
}
