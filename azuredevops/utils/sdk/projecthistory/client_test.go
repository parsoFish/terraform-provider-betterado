//go:build all || projecthistory

package projecthistory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const projectHistoryLocationsBody = `{"count":1,"value":[{"id":"6488a877-4749-4954-82ea-7340d36be9f2","area":"core","resourceName":"projectHistory","routeTemplate":"_apis/{resource}","resourceVersion":2,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"}]}`

func TestGetProjectHistory_DecodesRevisionsAndSendsMinRevision(t *testing.T) {
	var gotPath, gotQuery, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(projectHistoryLocationsBody))
			return
		}
		gotPath, gotQuery, gotAccept = r.URL.Path, r.URL.RawQuery, r.Header.Get("Accept")
		_, _ = w.Write([]byte(`{"count":1,"value":[{"id":"b3ba4c8d-947a-4423-b78c-a94606e8b8c8","name":"p","state":"deleting","visibility":"systemPrivate","revision":10160,"lastUpdateTime":"2026-07-04T06:44:18.15Z","properties":[]}]}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))

	min := int64(10160)
	history, err := c.GetProjectHistory(context.Background(), &min)
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.Equal(t, "p", *history[0].Name)
	assert.Equal(t, uint64(10160), *history[0].Revision)
	assert.Equal(t, "/_apis/projectHistory", gotPath)
	assert.Contains(t, gotAccept, "api-version=7.1-preview.2")
	assert.Equal(t, "minRevision=10160", gotQuery)

	_, err = c.GetProjectHistory(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, "", gotQuery)
}

func TestGetProjectHistory_ErrorIsReturned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(projectHistoryLocationsBody))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"denied"}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))

	_, err := c.GetProjectHistory(context.Background(), nil)
	require.Error(t, err)
}
