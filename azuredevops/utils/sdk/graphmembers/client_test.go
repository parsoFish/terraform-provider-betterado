//go:build all || graphmembers

package graphmembers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const graphMembersLocationsBody = `{"count":3,"value":[
 {"id":"8b9ecdb2-b752-485a-8418-cc15cf12ee07","area":"Graph","resourceName":"Members","routeTemplate":"_apis/{area}/{resource}","resourceVersion":2,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"0.0"},
 {"id":"b9af63a7-5db6-4af8-aae7-387f775ea9c6","area":"Graph","resourceName":"Members","routeTemplate":"_apis/{area}/{resource}/{memberDescriptor}","resourceVersion":2,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"0.0"},
 {"id":"3d74d524-ae3d-4d24-a9a7-f8a5cf82347a","area":"Graph","resourceName":"MemberLookup","routeTemplate":"_apis/{area}/{resource}","resourceVersion":1,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"0.0"}
]}`

// graphMembersServer serves the location document and delegates every other
// request to handler.
func graphMembersServer(t *testing.T, handler http.HandlerFunc) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(graphMembersLocationsBody))
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL))
}

func graphMembersStr(s string) *string { return &s }

func TestGraphMembersClient_GetMember(t *testing.T) {
	var gotPath, gotAccept string
	c := graphMembersServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAccept = r.URL.Path, r.Header.Get("Accept")
		_, _ = w.Write([]byte(`{"descriptor":"aad.abc","displayName":"A","directoryAlias":"a","isDeletedInOrigin":true,"metaType":"guest","origin":"aad"}`))
	})
	got, err := c.GetMember(context.Background(), &GetMemberArgs{MemberDescriptor: graphMembersStr("aad.abc")})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Graph/Members/aad.abc", gotPath)
	assert.Contains(t, gotAccept, "api-version=7.1-preview.2")
	assert.Equal(t, "aad.abc", *got.Descriptor)
	assert.Equal(t, "a", *got.DirectoryAlias)
	assert.True(t, *got.IsDeletedInOrigin)
	assert.Equal(t, "guest", *got.MetaType)
}

func TestGraphMembersClient_GetMember_RequiresDescriptor(t *testing.T) {
	c := graphMembersServer(t, func(http.ResponseWriter, *http.Request) {})
	_, err := c.GetMember(context.Background(), &GetMemberArgs{})
	require.Error(t, err)
	_, err = c.GetMember(context.Background(), nil)
	require.Error(t, err)
}

func TestGraphMembersClient_GetMember_ErrorIsReturned(t *testing.T) {
	c := graphMembersServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Resource not found"}`))
	})
	_, err := c.GetMember(context.Background(), &GetMemberArgs{MemberDescriptor: graphMembersStr("aad.x")})
	require.Error(t, err)
}

func TestGraphMembersClient_ListMembers_QueryAndContinuation(t *testing.T) {
	var gotQuery string
	c := graphMembersServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("X-MS-ContinuationToken", "next")
		_, _ = w.Write([]byte(`{"count":1,"value":[{"descriptor":"svc.1","subjectKind":"user"}]}`))
	})
	got, err := c.ListMembers(context.Background(), &ListMembersArgs{
		SubjectTypes:      &[]string{"svc", "aad"},
		ContinuationToken: graphMembersStr("tok"),
		ScopeDescriptor:   graphMembersStr("scp.1"),
	})
	require.NoError(t, err)
	assert.Contains(t, gotQuery, "subjectTypes=svc%2Caad")
	assert.Contains(t, gotQuery, "continuationToken=tok")
	assert.Contains(t, gotQuery, "scopeDescriptor=scp.1")
	require.Len(t, *got.Members, 1)
	assert.Equal(t, "svc.1", *(*got.Members)[0].Descriptor)
	assert.Equal(t, "next", got.ContinuationToken)
}

func TestGraphMembersClient_ListMembers_LastPageHasNoToken(t *testing.T) {
	c := graphMembersServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"count":0,"value":[]}`))
	})
	got, err := c.ListMembers(context.Background(), &ListMembersArgs{})
	require.NoError(t, err)
	assert.Empty(t, got.ContinuationToken)
	assert.Empty(t, *got.Members)
}

func TestGraphMembersClient_LookupMembers_PostsKeysAndParsesMap(t *testing.T) {
	var gotMethod string
	var gotBody map[string]any
	c := graphMembersServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		raw, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(raw, &gotBody))
		_, _ = w.Write([]byte(`{"aad.a":{"descriptor":"aad.a","displayName":"A"},"aad.b":null}`))
	})
	got, err := c.LookupMembers(context.Background(), &LookupMembersArgs{Descriptors: &[]string{"aad.a", "aad.b"}})
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, gotMethod)
	keys, ok := gotBody["lookupKeys"].([]any)
	require.True(t, ok, "body: %v", gotBody)
	assert.Len(t, keys, 2)
	assert.Equal(t, "A", *(*got)["aad.a"].DisplayName)
	_, hasB := (*got)["aad.b"]
	assert.False(t, hasB, "a null entry is a descriptor the service did not resolve")
}

func TestGraphMembersClient_LookupMembers_AcceptsWrappedMap(t *testing.T) {
	c := graphMembersServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"count":1,"value":{"aad.a":{"descriptor":"aad.a"}}}`))
	})
	got, err := c.LookupMembers(context.Background(), &LookupMembersArgs{Descriptors: &[]string{"aad.a"}})
	require.NoError(t, err)
	assert.Contains(t, strings.Join(keysOf(*got), ","), "aad.a")
}

func TestGraphMembersClient_LookupMembers_RequiresDescriptors(t *testing.T) {
	c := graphMembersServer(t, func(http.ResponseWriter, *http.Request) {})
	_, err := c.LookupMembers(context.Background(), &LookupMembersArgs{})
	require.Error(t, err)
	_, err = c.LookupMembers(context.Background(), &LookupMembersArgs{Descriptors: &[]string{}})
	require.Error(t, err)
}

func keysOf(m map[string]Member) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
