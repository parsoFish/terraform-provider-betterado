//go:build all || secure_file

package securefiles

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const secureFilesLocationsBody = `{"count":1,"value":[{"id":"adcfd8bc-b184-43ba-bd84-7c8c6a2ff421","area":"distributedtask","resourceName":"securefiles","routeTemplate":"{project}/_apis/{area}/{resource}/{secureFileId}","resourceVersion":1,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"7.1"}]}`

type secureFilesSeen struct {
	method, path, query, contentType, body string
}

// secureFilesTestClient serves the location document and answers every other
// request with status and body, recording the last one.
func secureFilesTestClient(t *testing.T, status int, body string) (Client, *secureFilesSeen) {
	t.Helper()
	seen := &secureFilesSeen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(secureFilesLocationsBody))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		*seen = secureFilesSeen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type"), string(raw)}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), seen
}

func secureFilesStr(s string) *string { return &s }

func TestUploadSecureFile_SendsOctetStreamWithNameAndAuthorization(t *testing.T) {
	c, seen := secureFilesTestClient(t, http.StatusOK, `{"id":"11111111-1111-1111-1111-111111111111","name":"cert.pfx"}`)
	yes := true
	got, err := c.UploadSecureFile(context.Background(), &UploadSecureFileArgs{
		Project: secureFilesStr("proj"), Name: secureFilesStr("cert.pfx"), Content: []byte("bytes"), AuthorizePipelines: &yes,
	})
	require.NoError(t, err)
	assert.Equal(t, "cert.pfx", *got.Name)
	assert.Equal(t, http.MethodPost, seen.method)
	assert.Equal(t, "/proj/_apis/distributedtask/securefiles", seen.path)
	assert.Contains(t, seen.query, "name=cert.pfx")
	assert.Contains(t, seen.query, "authorizePipelines=true")
	assert.True(t, strings.HasPrefix(seen.contentType, "application/octet-stream"), seen.contentType)
	assert.Equal(t, "bytes", seen.body)
}

func TestUploadSecureFile_OmitsAuthorizationWhenUnset(t *testing.T) {
	c, seen := secureFilesTestClient(t, http.StatusOK, `{"id":"11111111-1111-1111-1111-111111111111"}`)
	_, err := c.UploadSecureFile(context.Background(), &UploadSecureFileArgs{
		Project: secureFilesStr("proj"), Name: secureFilesStr("a"), Content: []byte("x"),
	})
	require.NoError(t, err)
	assert.NotContains(t, seen.query, "authorizePipelines")
}

func TestSecureFilesClient_RejectsMissingArguments(t *testing.T) {
	c, _ := secureFilesTestClient(t, http.StatusOK, `{}`)
	ctx := context.Background()
	id := uuid.New()
	_, err := c.UploadSecureFile(ctx, nil)
	assert.Error(t, err)
	_, err = c.UploadSecureFile(ctx, &UploadSecureFileArgs{Project: secureFilesStr("p")})
	assert.Error(t, err)
	_, err = c.GetSecureFile(ctx, &GetSecureFileArgs{Project: secureFilesStr("p")})
	assert.Error(t, err)
	_, err = c.GetSecureFilesByName(ctx, &GetSecureFilesByNameArgs{Project: secureFilesStr("p")})
	assert.Error(t, err)
	_, err = c.UpdateSecureFile(ctx, &UpdateSecureFileArgs{Project: secureFilesStr("p"), SecureFileID: &id})
	assert.Error(t, err)
	assert.Error(t, c.DeleteSecureFile(ctx, &DeleteSecureFileArgs{SecureFileID: &id}))
}

func TestGetSecureFile_ByID(t *testing.T) {
	c, seen := secureFilesTestClient(t, http.StatusOK, `{"id":"11111111-1111-1111-1111-111111111111","name":"n","properties":{"k":"v"}}`)
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	got, err := c.GetSecureFile(context.Background(), &GetSecureFileArgs{Project: secureFilesStr("proj"), SecureFileID: &id})
	require.NoError(t, err)
	assert.Equal(t, "v", (*got.Properties)["k"])
	assert.Equal(t, http.MethodGet, seen.method)
	assert.Equal(t, "/proj/_apis/distributedtask/securefiles/"+id.String(), seen.path)
}

func TestGetSecureFile_NotFoundIsAnError(t *testing.T) {
	c, _ := secureFilesTestClient(t, http.StatusNotFound, `{"message":"gone"}`)
	id := uuid.New()
	got, err := c.GetSecureFile(context.Background(), &GetSecureFileArgs{Project: secureFilesStr("proj"), SecureFileID: &id})
	require.Error(t, err)
	assert.Nil(t, got)
	var wrapped azuredevops.WrappedError
	require.ErrorAs(t, err, &wrapped)
	assert.Equal(t, http.StatusNotFound, *wrapped.StatusCode)
}

func TestGetSecureFilesByName_KeepsOnlyExactNames(t *testing.T) {
	c, seen := secureFilesTestClient(t, http.StatusOK, `{"count":3,"value":[{"name":"cert.pfx"},{"name":"cert.pfx.bak"},{"name":"CERT.PFX"}]}`)
	got, err := c.GetSecureFilesByName(context.Background(), &GetSecureFilesByNameArgs{Project: secureFilesStr("proj"), Name: secureFilesStr("cert.pfx")})
	require.NoError(t, err)
	require.Len(t, *got, 2)
	assert.Contains(t, seen.query, "name=cert.pfx")
	for _, f := range *got {
		assert.True(t, strings.EqualFold(*f.Name, "cert.pfx"))
	}
}

func TestUpdateSecureFile_PatchesJSON(t *testing.T) {
	c, seen := secureFilesTestClient(t, http.StatusOK, `{"id":"11111111-1111-1111-1111-111111111111","name":"new"}`)
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	props := map[string]string{"a": "b"}
	got, err := c.UpdateSecureFile(context.Background(), &UpdateSecureFileArgs{
		Project: secureFilesStr("proj"), SecureFileID: &id,
		SecureFile: &taskagent.SecureFile{Name: secureFilesStr("new"), Properties: &props},
	})
	require.NoError(t, err)
	assert.Equal(t, "new", *got.Name)
	assert.Equal(t, http.MethodPatch, seen.method)
	assert.True(t, strings.HasPrefix(seen.contentType, "application/json"), seen.contentType)
	assert.JSONEq(t, `{"name":"new","properties":{"a":"b"}}`, seen.body)
}

func TestDeleteSecureFile(t *testing.T) {
	c, seen := secureFilesTestClient(t, http.StatusNoContent, ``)
	id := uuid.New()
	require.NoError(t, c.DeleteSecureFile(context.Background(), &DeleteSecureFileArgs{Project: secureFilesStr("proj"), SecureFileID: &id}))
	assert.Equal(t, http.MethodDelete, seen.method)
	assert.Equal(t, "/proj/_apis/distributedtask/securefiles/"+id.String(), seen.path)
}
