//go:build all || releaseinstancereads

package releaseinstancereads

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const releaseInstanceReadsLocationsBody = `{"count":2,"value":[
{"id":"f2571c27-bf50-4938-b396-32d109ddef26","area":"Release","resourceName":"agentartifacts","routeTemplate":"{project}/_apis/{area}/releases/{releaseId}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"250c7158-852e-4130-a00f-a0cce9b72d05","area":"Release","resourceName":"approvals","routeTemplate":"{project}/_apis/{area}/{resource}/{approvalStepId}/history","resourceVersion":3,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"}]}`

func releaseInstanceReadsWrite(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("writing the fixture response: %v", err)
	}
}

func releaseInstanceReadsTestClient(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			releaseInstanceReadsWrite(t, w, releaseInstanceReadsLocationsBody)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}
}

func releaseInstanceReadsStr(s string) *string { return &s }
func releaseInstanceReadsInt(i int) *int       { return &i }

func TestReleaseInstanceReads_GetAgentArtifactDefinitions(t *testing.T) {
	var gotPath, gotMethod string
	c := releaseInstanceReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		releaseInstanceReadsWrite(t, w, `{"count":2,"value":[{"alias":"_build","artifactType":"build","name":"Contoso Web CI","version":"42","details":"{\"x\":1}"},{"alias":"_repo","artifactType":"gitHub"}]}`)
	})
	got, err := c.GetAgentArtifactDefinitions(context.Background(), GetAgentArtifactDefinitionsArgs{
		Project: releaseInstanceReadsStr("Fabrikam"), ReleaseId: releaseInstanceReadsInt(7),
	})
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, gotMethod)
	assert.Equal(t, "/Fabrikam/_apis/Release/releases/7/agentartifacts", gotPath)
	require.Len(t, *got, 2)
	assert.Equal(t, "_build", *(*got)[0].Alias)
	assert.Equal(t, "build", string(*(*got)[0].ArtifactType))
	assert.Equal(t, "42", *(*got)[0].Version)
	assert.Nil(t, (*got)[1].Version)
}

func TestReleaseInstanceReads_GetAgentArtifactDefinitionsEmpty(t *testing.T) {
	c := releaseInstanceReadsTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		releaseInstanceReadsWrite(t, w, `{"count":0,"value":[]}`)
	})
	got, err := c.GetAgentArtifactDefinitions(context.Background(), GetAgentArtifactDefinitionsArgs{
		Project: releaseInstanceReadsStr("Fabrikam"), ReleaseId: releaseInstanceReadsInt(7),
	})
	require.NoError(t, err)
	assert.Empty(t, *got)
}

func TestReleaseInstanceReads_GetApprovalHistory(t *testing.T) {
	var gotPath string
	c := releaseInstanceReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		releaseInstanceReadsWrite(t, w, `{"id":9,"status":"approved","attempt":2,"history":[{"revision":1,"comments":"looks fine","approver":{"displayName":"Ada Lovelace"},"createdOn":"2026-03-04T05:06:07Z"}]}`)
	})
	got, err := c.GetApprovalHistory(context.Background(), GetApprovalHistoryArgs{
		Project: releaseInstanceReadsStr("Fabrikam"), ApprovalStepId: releaseInstanceReadsInt(9),
	})
	require.NoError(t, err)
	assert.Equal(t, "/Fabrikam/_apis/Release/approvals/9/history", gotPath)
	assert.Equal(t, 9, *got.Id)
	require.Len(t, *got.History, 1)
	assert.Equal(t, "looks fine", *(*got.History)[0].Comments)
	assert.Equal(t, "Ada Lovelace", *(*got.History)[0].Approver.DisplayName)
}

func TestReleaseInstanceReads_RejectsMissingArguments(t *testing.T) {
	c := releaseInstanceReadsTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("no request is sent for a missing argument") })
	ctx := context.Background()

	_, err := c.GetAgentArtifactDefinitions(ctx, GetAgentArtifactDefinitionsArgs{ReleaseId: releaseInstanceReadsInt(1)})
	assert.Error(t, err)
	_, err = c.GetAgentArtifactDefinitions(ctx, GetAgentArtifactDefinitionsArgs{Project: releaseInstanceReadsStr("Fabrikam")})
	assert.Error(t, err)
	_, err = c.GetApprovalHistory(ctx, GetApprovalHistoryArgs{ApprovalStepId: releaseInstanceReadsInt(1)})
	assert.Error(t, err)
	_, err = c.GetApprovalHistory(ctx, GetApprovalHistoryArgs{Project: releaseInstanceReadsStr("Fabrikam")})
	assert.Error(t, err)
}

func TestReleaseInstanceReads_ReturnsServiceErrors(t *testing.T) {
	c := releaseInstanceReadsTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		releaseInstanceReadsWrite(t, w, `{"message":"release not found"}`)
	})
	_, err := c.GetAgentArtifactDefinitions(context.Background(), GetAgentArtifactDefinitionsArgs{
		Project: releaseInstanceReadsStr("Fabrikam"), ReleaseId: releaseInstanceReadsInt(7),
	})
	require.Error(t, err)
	_, err = c.GetApprovalHistory(context.Background(), GetApprovalHistoryArgs{
		Project: releaseInstanceReadsStr("Fabrikam"), ApprovalStepId: releaseInstanceReadsInt(7),
	})
	require.Error(t, err)
}
