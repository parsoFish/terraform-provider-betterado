//go:build all || orgcollection

package orgcollection

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func orgCollectionTestClient(t *testing.T, handler http.HandlerFunc) *ClientImpl {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &ClientImpl{BaseURL: server.URL, AuthHeader: "Basic abc", HTTP: server.Client()}
}

func TestOrgCollectionVsspsBaseURL(t *testing.T) {
	require.Equal(t, "https://vssps.dev.azure.com/fabrikam", VsspsBaseURL("https://dev.azure.com/Fabrikam/"))
	require.Equal(t, "https://vssps.dev.azure.com/contoso", VsspsBaseURL("https://dev.azure.com/contoso/project"))
	require.Equal(t, globalVsspsURL, VsspsBaseURL("https://tfs.example.invalid/tfs"))
}

func TestOrgCollectionGetCollection(t *testing.T) {
	c := orgCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/_apis/Organization/Collections/Me", r.URL.Path)
		require.Equal(t, apiVersion, r.URL.Query().Get("api-version"))
		require.Equal(t, "Basic abc", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"id":"11111111-1111-1111-1111-111111111111","name":"fabrikam","status":"enabled","properties":{"a":"b"}}`))
	})
	got, err := c.GetCollection(context.Background())
	require.NoError(t, err)
	require.Equal(t, "fabrikam", got.Name)
	require.Equal(t, "b", got.Properties["a"])
}

func TestOrgCollectionGetCollectionWithProperties(t *testing.T) {
	c := orgCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/_apis/Organization/Collections/Me", r.URL.Path)
		require.Equal(t, "*", r.URL.Query().Get("propertyNames"))
		_, _ = w.Write([]byte(`{"id":"abc","name":"fabrikam","properties":{"Key":{"$type":"System.String","$value":"v"}}}`))
	})
	got, err := c.GetCollectionWithProperties(context.Background())
	require.NoError(t, err)
	require.Equal(t, map[string]interface{}{"$type": "System.String", "$value": "v"}, got.Properties["Key"])

	plain := orgCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.URL.Query().Get("propertyNames"), "the plain read does not ask for the property bag")
		_, _ = w.Write([]byte(`{"id":"abc"}`))
	})
	_, err = plain.GetCollection(context.Background())
	require.NoError(t, err)
}

func TestOrgCollectionGetCollectionRejectsRecordWithoutID(t *testing.T) {
	c := orgCollectionTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	_, err := c.GetCollection(context.Background())
	require.ErrorContains(t, err, "no collection id")
}

func TestOrgCollectionStatusErrors(t *testing.T) {
	c := orgCollectionTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("gone"))
	})
	_, err := c.GetAvatar(context.Background(), "abc")
	require.Error(t, err)
	require.True(t, IsNotFound(err))
	require.ErrorContains(t, err, "HTTP 404: gone")
}

func TestOrgCollectionGetAvatar(t *testing.T) {
	c := orgCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/_apis/Organization/Collections/abc/Avatar", r.URL.Path)
		require.Equal(t, "png", r.URL.Query().Get("format"))
		w.Header().Set("Content-Type", "image/png; api-version=7.1-preview.1")
		_, _ = w.Write([]byte{1, 2, 3})
	})
	img, err := c.GetAvatar(context.Background(), "abc")
	require.NoError(t, err)
	require.Equal(t, []byte{1, 2, 3}, img.Data)
	require.Equal(t, "image/png", img.ContentType)
}

func TestOrgCollectionGetAvatarEmptyBody(t *testing.T) {
	c := orgCollectionTestClient(t, func(http.ResponseWriter, *http.Request) {})
	_, err := c.GetAvatar(context.Background(), "abc")
	require.ErrorContains(t, err, "empty")
}

func TestOrgCollectionSetAndDeleteAvatar(t *testing.T) {
	var methods []string
	c := orgCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Method == http.MethodPut {
			body, _ := io.ReadAll(r.Body)
			// The service takes the image as a bare JSON string of its base64 form,
			// not as an object (an object is refused as an unparsable image).
			require.Equal(t, `"CQgH"`, string(body))
			var payload []byte
			require.NoError(t, json.Unmarshal(body, &payload))
			require.Equal(t, []byte{9, 8, 7}, payload)
		}
	})
	require.NoError(t, c.SetAvatar(context.Background(), "abc", []byte{9, 8, 7}))
	require.NoError(t, c.DeleteAvatar(context.Background(), "abc"))
	require.Equal(t, []string{http.MethodPut, http.MethodDelete}, methods)
	require.ErrorContains(t, c.SetAvatar(context.Background(), "abc", nil), "empty")
}

func TestOrgCollectionRenameCollection(t *testing.T) {
	c := orgCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPatch, r.Method)
		body, _ := io.ReadAll(r.Body)
		require.JSONEq(t, `{"name":"contoso"}`, string(body))
		_, _ = w.Write([]byte(`{"id":"abc","name":"contoso"}`))
	})
	got, err := c.RenameCollection(context.Background(), "abc", "contoso")
	require.NoError(t, err)
	require.Equal(t, "contoso", got.Name)

	empty := orgCollectionTestClient(t, func(http.ResponseWriter, *http.Request) {})
	got, err = empty.RenameCollection(context.Background(), "abc", "contoso")
	require.NoError(t, err)
	require.Nil(t, got)
}

func TestOrgCollectionTransferOwnership(t *testing.T) {
	c := orgCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPatch, r.Method)
		require.Equal(t, "/_apis/Organization/Collections/abc", r.URL.Path)
		body, _ := io.ReadAll(r.Body)
		require.JSONEq(t, `{"owner":"22222222-2222-2222-2222-222222222222"}`, string(body))
		_, _ = w.Write([]byte(`{"id":"abc","name":"fabrikam","owner":"22222222-2222-2222-2222-222222222222"}`))
	})
	got, err := c.TransferOwnership(context.Background(), "abc", "22222222-2222-2222-2222-222222222222")
	require.NoError(t, err)
	require.Equal(t, "22222222-2222-2222-2222-222222222222", got.Owner)

	empty := orgCollectionTestClient(t, func(http.ResponseWriter, *http.Request) {})
	got, err = empty.TransferOwnership(context.Background(), "abc", "22222222-2222-2222-2222-222222222222")
	require.NoError(t, err)
	require.Nil(t, got, "an answer without a record carries no state: the caller polls")

	_, err = empty.TransferOwnership(context.Background(), "abc", " ")
	require.ErrorContains(t, err, "owner id is empty")
	_, err = empty.TransferOwnership(context.Background(), "", "22222222-2222-2222-2222-222222222222")
	require.ErrorContains(t, err, "collection id is empty")
}

func TestOrgCollectionPatchProperties(t *testing.T) {
	c := orgCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPatch, r.Method)
		require.Equal(t, "/_apis/Organization/Collections/abc/Properties", r.URL.Path)
		require.Equal(t, "application/json-patch+json", r.Header.Get("Content-Type"))
		body, _ := io.ReadAll(r.Body)
		require.JSONEq(t, `[{"op":"add","path":"/k","value":"v"},{"op":"remove","path":"/old"}]`, string(body))
	})
	err := c.PatchProperties(context.Background(), "abc", []PropertyPatchOperation{
		{Op: "add", Path: "/k", Value: "v"},
		{Op: "remove", Path: "/old"},
	})
	require.NoError(t, err)
	require.ErrorContains(t, c.PatchProperties(context.Background(), "abc", nil), "no operations")
	require.ErrorContains(t, c.PatchProperties(context.Background(), " ", []PropertyPatchOperation{{Op: "add"}}), "collection id")
}

func TestOrgCollectionRequiresCredentials(t *testing.T) {
	c := &ClientImpl{BaseURL: "http://127.0.0.1:1"}
	_, err := c.GetCollection(context.Background())
	require.ErrorContains(t, err, "no credentials")
}
