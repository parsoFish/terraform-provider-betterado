//go:build all || resource_test_extension_field

package testextensionfields

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type extensionFieldRecorded struct {
	method, path, query, body, accept, contentType string
}

// newExtensionFieldTestClient points the client straight at the test server (the
// host lookup is bypassed) and answers every request with status and reply.
func newExtensionFieldTestClient(t *testing.T, status int, reply string) (Client, *extensionFieldRecorded) {
	t.Helper()
	last := &extensionFieldRecorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*last = extensionFieldRecorded{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(body), accept: r.Header.Get("Accept"), contentType: r.Header.Get("Content-Type")}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	connection := azuredevops.NewAnonymousConnection(srv.URL)
	return &ClientImpl{Connection: connection, client: connection.GetClientByUrl(srv.URL), baseURL: srv.URL}, last
}

func TestUnitTestExtensionFieldClient_ListSendsScopeFilter(t *testing.T) {
	c, last := newExtensionFieldTestClient(t, http.StatusOK, `{"count":1,"value":[{"fieldId":42,"fieldName":"Region","fieldType":"string","scope":"testRun"}]}`)

	defs, err := c.List(context.Background(), "proj", test.CustomTestFieldScopeValues.All)
	require.NoError(t, err)
	require.Len(t, defs, 1)
	assert.Equal(t, 42, *defs[0].FieldId)
	assert.Equal(t, "Region", *defs[0].FieldName)
	assert.Equal(t, test.CustomTestFieldTypeValues.String, *defs[0].FieldType)
	assert.Equal(t, test.CustomTestFieldScopeValues.TestRun, *defs[0].Scope)

	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/proj/_apis/testresults/extensionfields", last.path)
	assert.Equal(t, "scopeFilter=all", last.query)
	assert.Contains(t, last.accept, "api-version=7.1-preview.1")
}

func TestUnitTestExtensionFieldClient_CreatePostsAnArrayAndReturnsTheStoredDefinition(t *testing.T) {
	c, last := newExtensionFieldTestClient(t, http.StatusOK, `[{"fieldId":7,"fieldName":"Region","fieldType":"string","scope":"testResult"}]`)
	name := "Region"
	fieldType := test.CustomTestFieldTypeValues.String
	scope := test.CustomTestFieldScopeValues.TestResult

	created, err := c.Create(context.Background(), "proj", test.CustomTestFieldDefinition{FieldName: &name, FieldType: &fieldType, Scope: &scope})
	require.NoError(t, err)
	assert.Equal(t, 7, *created.FieldId)

	assert.Equal(t, http.MethodPost, last.method)
	assert.JSONEq(t, `[{"fieldName":"Region","fieldType":"string","scope":"testResult"}]`, last.body)
	assert.Contains(t, last.contentType, "application/json")
}

func TestUnitTestExtensionFieldClient_CreateRefusesAnAmbiguousReply(t *testing.T) {
	c, _ := newExtensionFieldTestClient(t, http.StatusOK, `{"count":0,"value":[]}`)
	name := "Region"

	_, err := c.Create(context.Background(), "proj", test.CustomTestFieldDefinition{FieldName: &name})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "expected 1")
}

func TestUnitTestExtensionFieldClient_DeleteTargetsTheFieldID(t *testing.T) {
	c, last := newExtensionFieldTestClient(t, http.StatusNoContent, ``)

	require.NoError(t, c.Delete(context.Background(), "proj", 42))
	assert.Equal(t, http.MethodDelete, last.method)
	assert.Equal(t, "/proj/_apis/testresults/extensionfields/42", last.path)
}

func TestUnitTestExtensionFieldClient_ErrorsAreReturned(t *testing.T) {
	c, _ := newExtensionFieldTestClient(t, http.StatusForbidden, `{"message":"You are not authorized to access this API."}`)

	_, err := c.List(context.Background(), "proj", test.CustomTestFieldScopeValues.All)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not authorized")

	_, err = c.List(context.Background(), "", test.CustomTestFieldScopeValues.All)
	require.Error(t, err, "an empty project is refused before any request")
}
