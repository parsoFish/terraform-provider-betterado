//go:build all || extensionmgmtdata

package extensionmgmtdata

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

// extensionmgmtdataLocations is the resource-location document the service
// answers to an OPTIONS request (route templates copied from the live census).
const extensionmgmtdataLocations = `{"count":6,"value":[
{"id":"bbe06c18-1c8b-4fcd-b9c6-1535aaab8749","area":"ExtensionManagement","resourceName":"Data","routeTemplate":"_apis/{area}/InstalledExtensions/{publisherName}/{extensionName}/{resource}/Scopes/{scopeType}/{scopeValue}/Collections/{collectionName}/Documents/{documentId}","resourceVersion":1,"minVersion":"2.1","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"23a312e0-562d-42fb-a505-5a046b5635db","area":"ExtensionManagement","resourceName":"AuditLog","routeTemplate":"_apis/{area}/{resource}/{publisherName}/{extensionName}","resourceVersion":1,"minVersion":"5.1","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"f21cfc80-d2d2-4248-98bb-7820c74c4606","area":"ExtensionManagement","resourceName":"Authorizations","routeTemplate":"_apis/{area}/InstalledExtensions/{publisherName}/{extensionName}/{resource}/{registrationId}","resourceVersion":1,"minVersion":"3.0","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"e5cc8c09-407b-4867-8319-2ae3338cbf6f","area":"ExtensionManagement","resourceName":"Policies","routeTemplate":"_apis/{area}/{resource}/{userId}","resourceVersion":1,"minVersion":"2.2","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"216b978f-b164-424e-ada2-b77561e842b7","area":"ExtensionManagement","resourceName":"RequestedExtensions","routeTemplate":"_apis/{area}/{resource}","resourceVersion":1,"minVersion":"2.0","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"ba93e1f3-511c-4364-8b9c-eb98818f2e0b","area":"ExtensionManagement","resourceName":"RequestedExtensions","routeTemplate":"_apis/{area}/{resource}/{publisherName}/{extensionName}","resourceVersion":1,"minVersion":"2.0","maxVersion":"7.2","releasedVersion":"0.0"}
]}`

type extensionmgmtdataSeen struct {
	method, path, body string
}

// extensionmgmtdataServer answers every data request with status and body and
// records what it was sent.
func extensionmgmtdataServer(t *testing.T, status int, body string) (Client, *extensionmgmtdataSeen) {
	t.Helper()
	seen := &extensionmgmtdataSeen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(extensionmgmtdataLocations))
			return
		}
		b, _ := io.ReadAll(r.Body)
		seen.method, seen.path, seen.body = r.Method, r.URL.Path, string(b)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}, seen
}

func extensionmgmtdataStr(s string) *string { return &s }

func extensionmgmtdataCollection() CollectionArgs {
	return CollectionArgs{
		PublisherName:  extensionmgmtdataStr("pub"),
		ExtensionName:  extensionmgmtdataStr("ext"),
		ScopeType:      extensionmgmtdataStr("Default"),
		ScopeValue:     extensionmgmtdataStr("Current"),
		CollectionName: extensionmgmtdataStr("col"),
	}
}

const extensionmgmtdataDocPath = "/_apis/ExtensionManagement/InstalledExtensions/pub/ext/Data/Scopes/Default/Current/Collections/col/Documents"

func TestExtensionMgmtData_DocumentRoutesAndBodies(t *testing.T) {
	doc := `{"id":"d1","__etag":3,"n":12345678901234567890}`
	args := &DocumentArgs{CollectionArgs: extensionmgmtdataCollection(), DocumentID: extensionmgmtdataStr("d 1")}

	c, seen := extensionmgmtdataServer(t, http.StatusOK, doc)
	got, err := c.GetDocument(context.Background(), args)
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, seen.method)
	assert.Equal(t, extensionmgmtdataDocPath+"/d 1", seen.path, "the document id is one escaped path segment")
	assert.JSONEq(t, doc, string(got))
	assert.Contains(t, string(got), "12345678901234567890", "numbers are not reshaped")

	for method, call := range map[string]func(Client, *WriteDocumentArgs) (Document, error){
		http.MethodPost: func(c Client, a *WriteDocumentArgs) (Document, error) {
			return c.CreateDocument(context.Background(), a)
		},
		http.MethodPut: func(c Client, a *WriteDocumentArgs) (Document, error) { return c.SetDocument(context.Background(), a) },
	} {
		c, seen := extensionmgmtdataServer(t, http.StatusOK, doc)
		got, err := call(c, &WriteDocumentArgs{CollectionArgs: extensionmgmtdataCollection(), Document: Document(`{"id":"d1"}`)})
		require.NoError(t, err, method)
		assert.Equal(t, method, seen.method)
		assert.Equal(t, extensionmgmtdataDocPath, seen.path, "writes address the collection, the id travels in the body")
		assert.JSONEq(t, `{"id":"d1"}`, seen.body)
		assert.JSONEq(t, doc, string(got), "the write's own response is returned")
	}

	c, seen = extensionmgmtdataServer(t, http.StatusNoContent, "")
	require.NoError(t, c.DeleteDocument(context.Background(), args))
	assert.Equal(t, http.MethodDelete, seen.method)
	assert.Equal(t, extensionmgmtdataDocPath+"/d 1", seen.path)
}

func TestExtensionMgmtData_DocumentNotFoundKeepsStatus(t *testing.T) {
	c, _ := extensionmgmtdataServer(t, http.StatusNotFound, `{"message":"The collection does not exist","typeKey":"DocumentCollectionDoesNotExistException"}`)
	_, err := c.GetDocument(context.Background(), &DocumentArgs{CollectionArgs: extensionmgmtdataCollection(), DocumentID: extensionmgmtdataStr("x")})
	var wrapped azuredevops.WrappedError
	require.ErrorAs(t, err, &wrapped)
	require.NotNil(t, wrapped.StatusCode)
	assert.Equal(t, http.StatusNotFound, *wrapped.StatusCode)
}

func TestExtensionMgmtData_ListDocuments(t *testing.T) {
	for name, body := range map[string]string{
		"bare array": `[{"id":"a"},{"id":"b"}]`,
		"envelope":   `{"count":2,"value":[{"id":"a"},{"id":"b"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, seen := extensionmgmtdataServer(t, http.StatusOK, body)
			col := extensionmgmtdataCollection()
			docs, err := c.ListDocuments(context.Background(), &col)
			require.NoError(t, err)
			assert.Equal(t, extensionmgmtdataDocPath, seen.path)
			require.Len(t, docs, 2)
			assert.JSONEq(t, `{"id":"b"}`, string(docs[1]))
		})
	}
	c, _ := extensionmgmtdataServer(t, http.StatusOK, `null`)
	col := extensionmgmtdataCollection()
	docs, err := c.ListDocuments(context.Background(), &col)
	require.NoError(t, err)
	assert.NotNil(t, docs)
	assert.Empty(t, docs)
}

func TestExtensionMgmtData_ArgumentValidation(t *testing.T) {
	c, seen := extensionmgmtdataServer(t, http.StatusOK, `{}`)
	ctx := context.Background()
	col := extensionmgmtdataCollection()
	noScope := col
	noScope.ScopeType = nil

	_, err := c.GetDocument(ctx, nil)
	assert.Error(t, err)
	_, err = c.GetDocument(ctx, &DocumentArgs{CollectionArgs: col})
	assert.Error(t, err, "a document id is required")
	_, err = c.GetDocument(ctx, &DocumentArgs{CollectionArgs: noScope, DocumentID: extensionmgmtdataStr("x")})
	assert.Error(t, err, "a scope type is required")
	_, err = c.CreateDocument(ctx, &WriteDocumentArgs{CollectionArgs: col})
	assert.Error(t, err, "a body is required")
	_, err = c.CreateDocument(ctx, &WriteDocumentArgs{CollectionArgs: col, Document: Document(`{nope`)})
	assert.Error(t, err, "the body must be JSON")
	_, err = c.GetAuditLog(ctx, &ExtensionArgs{PublisherName: extensionmgmtdataStr("p")})
	assert.Error(t, err)
	_, err = c.GetAuthorization(ctx, &AuthorizationArgs{ExtensionArgs: ExtensionArgs{PublisherName: extensionmgmtdataStr("p"), ExtensionName: extensionmgmtdataStr("e")}})
	assert.Error(t, err, "a registration id is required")
	_, err = c.GetPolicy(ctx, &PolicyArgs{})
	assert.Error(t, err)
	_, err = c.GetRequestedExtensions(ctx, &RequestedExtensionsArgs{PublisherName: extensionmgmtdataStr("p")})
	assert.Error(t, err, "publisher without extension is refused")
	assert.Empty(t, seen.method, "no request is sent for invalid arguments")
}

func TestExtensionMgmtData_AuditLog(t *testing.T) {
	body := `{"publisherName":"p","extensionName":"e","entries":[{"auditAction":"I","auditDate":"2025-06-07T03:55:51.64Z","comment":null,"updatedBy":{"id":"u1","displayName":"U"}}]}`
	c, seen := extensionmgmtdataServer(t, http.StatusOK, body)
	log, err := c.GetAuditLog(context.Background(), &ExtensionArgs{PublisherName: extensionmgmtdataStr("p"), ExtensionName: extensionmgmtdataStr("e")})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/ExtensionManagement/AuditLog/p/e", seen.path)
	require.NotNil(t, log.Entries)
	require.Len(t, *log.Entries, 1)
	assert.Equal(t, "I", *(*log.Entries)[0].AuditAction)
	assert.Equal(t, "u1", *(*log.Entries)[0].UpdatedBy.Id)

	// A built-in extension has no history: the service answers a null body.
	c, _ = extensionmgmtdataServer(t, http.StatusOK, `null`)
	log, err = c.GetAuditLog(context.Background(), &ExtensionArgs{PublisherName: extensionmgmtdataStr("ms"), ExtensionName: extensionmgmtdataStr("feed")})
	require.NoError(t, err)
	require.NotNil(t, log)
	assert.Nil(t, log.Entries)
}

func TestExtensionMgmtData_AuthorizationPolicyAndRequests(t *testing.T) {
	c, seen := extensionmgmtdataServer(t, http.StatusOK, `{"id":"a71342af-7fec-439b-b797-b5fef5ffac25","scopes":["vso.work"]}`)
	auth, err := c.GetAuthorization(context.Background(), &AuthorizationArgs{
		ExtensionArgs:  ExtensionArgs{PublisherName: extensionmgmtdataStr("p"), ExtensionName: extensionmgmtdataStr("e")},
		RegistrationID: extensionmgmtdataStr("a71342af-7fec-439b-b797-b5fef5ffac25"),
	})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/ExtensionManagement/InstalledExtensions/p/e/Authorizations/a71342af-7fec-439b-b797-b5fef5ffac25", seen.path)
	assert.Equal(t, []string{"vso.work"}, *auth.Scopes)

	c, seen = extensionmgmtdataServer(t, http.StatusOK, `{"userId":"u","displayName":"D","permissions":{"install":"all","request":"none"}}`)
	policy, err := c.GetPolicy(context.Background(), &PolicyArgs{UserID: extensionmgmtdataStr("me")})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/ExtensionManagement/Policies/me", seen.path)
	assert.Equal(t, "none", *policy.Permissions.Request)

	body := `{"count":1,"value":[{"publisherName":"p","extensionName":"e","requestCount":1,"extensionRequests":[{"requestState":"open","requestMessage":"pls"}]}]}`
	c, seen = extensionmgmtdataServer(t, http.StatusOK, body)
	reqs, err := c.GetRequestedExtensions(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, "/_apis/ExtensionManagement/RequestedExtensions", seen.path)
	require.Len(t, reqs, 1)
	assert.Equal(t, 1, *reqs[0].RequestCount)

	c, seen = extensionmgmtdataServer(t, http.StatusOK, `{"count":0,"value":[]}`)
	reqs, err = c.GetRequestedExtensions(context.Background(), &RequestedExtensionsArgs{PublisherName: extensionmgmtdataStr("p"), ExtensionName: extensionmgmtdataStr("e")})
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(seen.path, "/RequestedExtensions/p/e"), seen.path)
	assert.NotNil(t, reqs)
	assert.Empty(t, reqs)

	// The per-extension route may answer one object or a bare array.
	for name, payload := range map[string]string{
		"single object": `{"publisherName":"p","extensionName":"e","requestCount":2}`,
		"bare array":    `[{"publisherName":"p","extensionName":"e","requestCount":2}]`,
	} {
		c, _ = extensionmgmtdataServer(t, http.StatusOK, payload)
		reqs, err = c.GetRequestedExtensions(context.Background(), &RequestedExtensionsArgs{PublisherName: extensionmgmtdataStr("p"), ExtensionName: extensionmgmtdataStr("e")})
		require.NoError(t, err, name)
		require.Len(t, reqs, 1, name)
		assert.Equal(t, 2, *reqs[0].RequestCount, name)
	}
}

func TestExtensionMgmtData_PolicyModelRoundTrips(t *testing.T) {
	var p ExtensionPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"userId":"u","displayName":"D","permissions":{"install":"all","request":"all"}}`), &p))
	assert.Equal(t, "u", *p.UserID)
	assert.Equal(t, "all", *p.Permissions.Install)
}
