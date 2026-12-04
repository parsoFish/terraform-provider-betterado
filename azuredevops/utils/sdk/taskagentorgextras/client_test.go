//go:build all || taskagent_org_extras

package taskagentorgextras

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const orgExtrasLocationsBody = `{"count":5,"value":[
 {"id":"1f1f0557-c445-42a6-b4a0-0df605a3a0f8","area":"distributedtask","resourceName":"resourcelimits","routeTemplate":"_apis/{area}/{resource}","resourceVersion":1,"minVersion":"5.0","maxVersion":"7.2","releasedVersion":"0.0"},
 {"id":"f9f0f436-b8a1-4475-9041-1ccdbf8f0128","area":"distributedtask","resourceName":"hublicense","routeTemplate":"_apis/{area}/{resource}/{hubName}","resourceVersion":3,"minVersion":"3.0","maxVersion":"7.2","releasedVersion":"7.1"},
 {"id":"60aac929-f0cd-4bc8-9ce4-6b30e8f1b1bd","area":"distributedtask","resourceName":"tasks","routeTemplate":"_apis/{area}/{resource}/{taskId}/{versionString}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"7.1"},
 {"id":"80572e16-58f0-4419-ac07-d19fde32195c","area":"distributedtask","resourceName":"maintenancedefinitions","routeTemplate":"_apis/{area}/pools/{poolId}/{resource}/{definitionId}","resourceVersion":1,"minVersion":"3.2","maxVersion":"7.2","releasedVersion":"0.0"},
 {"id":"7abe49bc-6acb-41ca-ad17-9d738ba6601f","area":"distributedtask","resourceName":"taskgroupsquery","routeTemplate":"{project}/_apis/{area}/{resource}","resourceVersion":1,"minVersion":"7.2","maxVersion":"7.2","releasedVersion":"0.0"}
]}`

// orgExtrasRequest is what the test server saw.
type orgExtrasRequest struct {
	method, path, query, contentType, accept, body string
}

// orgExtrasServer serves the location document and answers every other request
// with status and body, recording it.
type orgExtrasServer struct {
	mu       sync.Mutex
	requests []orgExtrasRequest
	status   int
	body     string
}

func (s *orgExtrasServer) last() orgExtrasRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[len(s.requests)-1]
}

func newOrgExtrasTestClient(t *testing.T, status int, body string) (Client, *orgExtrasServer) {
	t.Helper()
	state := &orgExtrasServer{status: status, body: body}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(orgExtrasLocationsBody))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		state.mu.Lock()
		state.requests = append(state.requests, orgExtrasRequest{
			method: r.Method, path: r.URL.Path, query: r.URL.RawQuery,
			contentType: r.Header.Get("Content-Type"), accept: r.Header.Get("Accept"), body: string(raw),
		})
		state.mu.Unlock()
		w.WriteHeader(state.status)
		_, _ = w.Write([]byte(state.body))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), state
}

func TestGetResourceLimits_DecodesQuotaID(t *testing.T) {
	c, srv := newOrgExtrasTestClient(t, 200, `{"count":2,"value":[
	  {"hostId":"c7331e41-8ebd-4afb-a765-7929e93c660f","parallelismTag":"Private","isHosted":true,"totalCount":1,"totalMinutes":1800,"resourceLimitsData":{"FreeCount":"1"}},
	  {"parallelismTag":"Quota","quotaId":"20aa9d42-d96c-4e16-8cda-742909822b47","isPremium":true,"totalCount":0}]}`)
	got, err := c.GetResourceLimits(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "/_apis/distributedtask/resourcelimits", srv.last().path)
	assert.Contains(t, srv.last().accept, "api-version=7.1-preview.1")
	assert.Equal(t, 1800, *got[0].TotalMinutes)
	assert.Equal(t, "1", got[0].ResourceLimitsData["FreeCount"])
	assert.Nil(t, got[0].QuotaID)
	assert.Equal(t, "20aa9d42-d96c-4e16-8cda-742909822b47", got[1].QuotaID.String())
}

func TestHubLicense_GetAndUpdate(t *testing.T) {
	c, srv := newOrgExtrasTestClient(t, 200, `{"freeLicenseCount":1,"purchasedLicenseCount":4,"hostedLicensesArePremium":true}`)
	got, err := c.GetHubLicense(context.Background(), "build")
	require.NoError(t, err)
	assert.Equal(t, 4, *got.PurchasedLicenseCount)
	assert.Equal(t, http.MethodGet, srv.last().method)
	assert.Equal(t, "/_apis/distributedtask/hublicense/build", srv.last().path)

	n := 6
	updated, err := c.UpdateHubLicense(context.Background(), "release", taskagent.TaskHubLicenseDetails{PurchasedLicenseCount: &n})
	require.NoError(t, err)
	assert.Equal(t, 4, *updated.PurchasedLicenseCount)
	req := srv.last()
	assert.Equal(t, http.MethodPut, req.method)
	assert.Equal(t, "/_apis/distributedtask/hublicense/release", req.path)
	assert.Contains(t, req.contentType, "application/json")
	assert.JSONEq(t, `{"purchasedLicenseCount":6}`, req.body)

	_, err = c.GetHubLicense(context.Background(), "")
	require.Error(t, err)
	_, err = c.UpdateHubLicense(context.Background(), "", taskagent.TaskHubLicenseDetails{})
	require.Error(t, err)
}

func TestTaskDefinitions_ListGetUploadDelete(t *testing.T) {
	id := uuid.MustParse("4ab0c6a4-0d68-4a0c-8e2a-d3f4a1d8f3a7")
	c, srv := newOrgExtrasTestClient(t, 200, `{"count":2,"value":[{"name":"Greeter","version":{"major":1,"minor":0,"patch":0}},{"name":"Greeter","version":{"major":2,"minor":0,"patch":0}}]}`)

	defs, err := c.ListTaskDefinitions(context.Background(), id)
	require.NoError(t, err)
	require.Len(t, defs, 2)
	assert.Equal(t, "/_apis/distributedtask/tasks/"+id.String(), srv.last().path, "no version segment when listing")

	srv.mu.Lock()
	srv.body = `{"name":"Greeter","version":{"major":1,"minor":2,"patch":3}}`
	srv.mu.Unlock()
	def, err := c.GetTaskDefinition(context.Background(), id, "1.2.3")
	require.NoError(t, err)
	assert.Equal(t, "Greeter", *def.Name)
	assert.Equal(t, "/_apis/distributedtask/tasks/"+id.String()+"/1.2.3", srv.last().path)

	uploaded, err := c.UploadTaskDefinition(context.Background(), id, []byte("PK-zip-bytes"), false)
	require.NoError(t, err)
	assert.Equal(t, "Greeter", *uploaded.Name)
	req := srv.last()
	assert.Equal(t, http.MethodPut, req.method)
	assert.Equal(t, "/_apis/distributedtask/tasks/"+id.String(), req.path)
	assert.Equal(t, "overwrite=false", req.query)
	assert.True(t, strings.HasPrefix(req.contentType, "application/octet-stream"), req.contentType)
	assert.Equal(t, "PK-zip-bytes", req.body)

	require.NoError(t, c.DeleteTaskDefinition(context.Background(), id, "1.2.3"))
	assert.Equal(t, http.MethodDelete, srv.last().method)
	assert.Equal(t, "/_apis/distributedtask/tasks/"+id.String()+"/1.2.3", srv.last().path)

	_, err = c.UploadTaskDefinition(context.Background(), id, nil, true)
	require.Error(t, err)
	_, err = c.GetTaskDefinition(context.Background(), id, "")
	require.Error(t, err)
	require.Error(t, c.DeleteTaskDefinition(context.Background(), id, ""))
}

func TestUploadTaskDefinition_EmptyResponse(t *testing.T) {
	c, _ := newOrgExtrasTestClient(t, 204, "")
	def, err := c.UploadTaskDefinition(context.Background(), uuid.New(), []byte("zip"), true)
	require.NoError(t, err)
	assert.Nil(t, def)
}

func TestTaskDefinitions_NotFoundIsRecognised(t *testing.T) {
	c, _ := newOrgExtrasTestClient(t, 404, `{"message":"No task definition found","typeKey":"TaskDefinitionNotFoundException"}`)
	_, err := c.GetTaskDefinition(context.Background(), uuid.New(), "9.9.9")
	require.Error(t, err)
	assert.True(t, IsNotFound(err), "%T %v", err, err)

	c, _ = newOrgExtrasTestClient(t, 403, `{"message":"not authorized"}`)
	_, err = c.GetTaskDefinition(context.Background(), uuid.New(), "1.0.0")
	require.Error(t, err)
	assert.False(t, IsNotFound(err))
	assert.False(t, IsNotFound(nil))
}

func TestGetMaintenanceDefinitions(t *testing.T) {
	c, srv := newOrgExtrasTestClient(t, 200, `{"count":1,"value":[{"id":3,"enabled":true,"jobTimeoutInMinutes":60,"scheduleSetting":{"daysToBuild":"monday","startHours":3}}]}`)
	defs, err := c.GetMaintenanceDefinitions(context.Background(), 7)
	require.NoError(t, err)
	require.Len(t, defs, 1)
	assert.Equal(t, 3, *defs[0].Id)
	assert.Equal(t, 3, *defs[0].ScheduleSetting.StartHours)
	assert.Equal(t, "/_apis/distributedtask/pools/7/maintenancedefinitions", srv.last().path)

	c, _ = newOrgExtrasTestClient(t, 200, `{"count":0,"value":[]}`)
	defs, err = c.GetMaintenanceDefinitions(context.Background(), 1)
	require.NoError(t, err)
	assert.Empty(t, defs)
}

func TestQueryTaskGroups(t *testing.T) {
	id := uuid.MustParse("3dc37e79-a0cb-4b4c-b91c-bfe8d5957dba")
	c, srv := newOrgExtrasTestClient(t, 200, `{"count":1,"value":[{"id":"3dc37e79-a0cb-4b4c-b91c-bfe8d5957dba","name":"deploy-steps","revision":2}]}`)
	groups, err := c.QueryTaskGroups(context.Background(), "Fabrikam", TaskGroupQuery{IDs: []uuid.UUID{id}, Names: []string{"deploy-steps"}})
	require.NoError(t, err)
	require.Len(t, groups, 1)
	assert.Equal(t, "deploy-steps", *groups[0].Name)

	req := srv.last()
	assert.Equal(t, http.MethodPost, req.method)
	assert.Equal(t, "/Fabrikam/_apis/distributedtask/taskgroupsquery", req.path)
	assert.Contains(t, req.accept, "api-version=7.2-preview.1")
	assert.JSONEq(t, `{"ids":["3dc37e79-a0cb-4b4c-b91c-bfe8d5957dba"],"names":["deploy-steps"]}`, req.body)

	_, err = c.QueryTaskGroups(context.Background(), "", TaskGroupQuery{})
	require.Error(t, err)
}
