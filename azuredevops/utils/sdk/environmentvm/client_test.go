//go:build all || resource_environment_virtual_machine_group

package environmentvm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const environmentVMLocationsBody = `{"count":4,"value":[
{"id":"173a6347-3ddc-4637-8020-cce67d48909f","area":"environments","resourceName":"virtualmachinegroups","routeTemplate":"{project}/_apis/pipelines/environments/{environmentId}/providers/{resource}/{resourceId}","resourceVersion":1,"minVersion":"5.2","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"3a3b5cf7-b7f7-4593-b9f5-58f170145e8d","area":"environments","resourceName":"virtualmachines","routeTemplate":"{project}/_apis/pipelines/environments/{environmentId}/providers/virtualmachinegroups/{resourceId}/{resource}","resourceVersion":1,"minVersion":"5.2","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"20cb45c7-bd6c-401e-b7e0-a634beda2683","area":"environments","resourceName":"vmresource","routeTemplate":"{project}/_apis/pipelines/environments/{environmentId}/providers/virtualmachines/{resourceId}","resourceVersion":1,"minVersion":"5.2","maxVersion":"7.2","releasedVersion":"7.1"},
{"id":"d28f3dfe-5bb8-4b06-8420-0452882a4957","area":"environments","resourceName":"pool","routeTemplate":"{project}/_apis/pipelines/environments/{environmentId}/providers/virtualmachines/pool","resourceVersion":1,"minVersion":"5.2","maxVersion":"7.2","releasedVersion":"7.1"}]}`

type environmentVMRecorded struct {
	method, path, body, contentType string
}

// newEnvironmentVMTestClient serves the location document and answers every
// other request with the given status and body, recording the last request.
func newEnvironmentVMTestClient(t *testing.T, status int, reply string) (Client, *environmentVMRecorded) {
	t.Helper()
	last := &environmentVMRecorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(environmentVMLocationsBody))
			return
		}
		body, _ := io.ReadAll(r.Body)
		*last = environmentVMRecorded{method: r.Method, path: r.URL.Path, body: string(body), contentType: r.Header.Get("Content-Type")}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return NewClient(context.Background(), azuredevops.NewAnonymousConnection(srv.URL)), last
}

const environmentVMNotFoundBody = `{"$id":"1","innerException":null,"message":"Resource with ID 7 does not exist in environment ID 3 of the current project.","typeName":"Microsoft.TeamFoundation.DistributedTask.WebApi.EnvironmentResourceNotFoundException, Microsoft.TeamFoundation.DistributedTask.WebApi","typeKey":"EnvironmentResourceNotFoundException","errorCode":0,"eventId":3000}`

func TestEnvironmentVMClient_CreateGroupPostsTheName(t *testing.T) {
	c, last := newEnvironmentVMTestClient(t, http.StatusOK, `{"id":85,"name":"grp","poolId":1046}`)

	group, err := c.CreateVirtualMachineGroup(context.Background(), "proj", 295, "grp")
	require.NoError(t, err)
	assert.Equal(t, 85, *group.Id)
	assert.Equal(t, 1046, *group.PoolId)
	assert.Equal(t, http.MethodPost, last.method)
	assert.Equal(t, "/proj/_apis/pipelines/environments/295/providers/virtualmachinegroups", last.path)
	assert.JSONEq(t, `{"name":"grp"}`, last.body)
	assert.Contains(t, last.contentType, "application/json")
}

func TestEnvironmentVMClient_GroupRoutes(t *testing.T) {
	c, last := newEnvironmentVMTestClient(t, http.StatusOK, `{"id":85,"name":"grp"}`)

	_, err := c.GetVirtualMachineGroup(context.Background(), "proj", 295, 85)
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/proj/_apis/pipelines/environments/295/providers/virtualmachinegroups/85", last.path)

	require.NoError(t, c.DeleteVirtualMachineGroup(context.Background(), "proj", 295, 85))
	assert.Equal(t, http.MethodDelete, last.method)
	assert.Equal(t, "/proj/_apis/pipelines/environments/295/providers/virtualmachinegroups/85", last.path)
}

func TestEnvironmentVMClient_ListGroupVirtualMachines(t *testing.T) {
	c, last := newEnvironmentVMTestClient(t, http.StatusOK, `{"count":1,"value":[{"id":4,"tags":["web"],"agent":{"id":12,"name":"vm-agent"}}]}`)

	machines, err := c.ListGroupVirtualMachines(context.Background(), "proj", 295, 85)
	require.NoError(t, err)
	require.Len(t, machines, 1)
	assert.Equal(t, 4, *machines[0].Id)
	assert.Equal(t, "vm-agent", *machines[0].Agent.Name)
	assert.Equal(t, "/proj/_apis/pipelines/environments/295/providers/virtualmachinegroups/85/virtualmachines", last.path)
}

func TestEnvironmentVMClient_CreateResourceWrapsTheMachine(t *testing.T) {
	c, last := newEnvironmentVMTestClient(t, http.StatusOK, `{"id":7,"name":"vm","tags":["a"]}`)

	name, tags, agent := "vm", []string{"a"}, 12
	machine := newTestMachine(name, tags, agent)
	created, err := c.CreateVirtualMachineResource(context.Background(), "proj", 295, machine)
	require.NoError(t, err)
	assert.Equal(t, 7, *created.Id)
	assert.Equal(t, http.MethodPost, last.method)
	assert.Equal(t, "/proj/_apis/pipelines/environments/295/providers/virtualmachines", last.path)
	assert.JSONEq(t, `{"virtualMachineResource":{"name":"vm","tags":["a"],"agent":{"id":12}}}`, last.body)
}

func TestEnvironmentVMClient_GetResourceSearchesTheList(t *testing.T) {
	c, last := newEnvironmentVMTestClient(t, http.StatusOK, `{"count":2,"value":[{"id":5,"name":"a"},{"id":7,"name":"b","tags":["x"]}]}`)

	machine, err := c.GetVirtualMachineResource(context.Background(), "proj", 295, 7)
	require.NoError(t, err)
	assert.Equal(t, "b", *machine.Name)
	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/proj/_apis/pipelines/environments/295/providers/virtualmachines", last.path,
		"the single-machine route answers 501, so the list is read")

	_, err = c.GetVirtualMachineResource(context.Background(), "proj", 295, 99)
	require.Error(t, err)
	assert.True(t, IsNotFound(err), "a machine missing from the list is not found: %v", err)
}

func TestEnvironmentVMClient_UpdateResourceTagsPatchesTagsAndAgent(t *testing.T) {
	c, last := newEnvironmentVMTestClient(t, http.StatusOK, `{"id":7,"name":"vm","tags":["b"]}`)

	agent := taskagent.TaskAgent{Id: new(int), Name: new(string), Version: new(string)}
	*agent.Id, *agent.Name, *agent.Version = 12, "vm", "2.220.0"
	updated, err := c.UpdateVirtualMachineResourceTags(context.Background(), "proj", 295, 7, "vm", []string{"b"}, agent)
	require.NoError(t, err)
	assert.Equal(t, []string{"b"}, *updated.Tags)
	assert.Equal(t, http.MethodPatch, last.method)
	assert.Equal(t, "/proj/_apis/pipelines/environments/295/providers/virtualmachines/7", last.path)
	assert.JSONEq(t, `{"id":7,"name":"vm","tags":["b"],"environmentReference":{"id":295},"agent":{"id":12,"name":"vm","version":"2.220.0"}}`, last.body,
		"the service refuses a tag update that does not name the machine, its environment and its agent")

	_, err = c.UpdateVirtualMachineResourceTags(context.Background(), "proj", 295, 7, "vm", nil, agent)
	require.NoError(t, err)
	assert.Contains(t, last.body, `"tags":[]`, "clearing the tags sends an empty list, not an absent field")
}

func TestEnvironmentVMClient_DeleteResourceAndPool(t *testing.T) {
	c, last := newEnvironmentVMTestClient(t, http.StatusOK, `{"id":1046,"name":"pool"}`)

	require.NoError(t, c.DeleteVirtualMachineResource(context.Background(), "proj", 295, 7))
	assert.Equal(t, http.MethodDelete, last.method)
	assert.Equal(t, "/proj/_apis/pipelines/environments/295/providers/virtualmachines/7", last.path)

	pool, err := c.GetVirtualMachinePool(context.Background(), "proj", 295)
	require.NoError(t, err)
	assert.Equal(t, 1046, *pool.Id)
	assert.Equal(t, "/proj/_apis/pipelines/environments/295/providers/virtualmachines/pool", last.path)
}

func TestEnvironmentVMClient_ARequiredArgumentIsChecked(t *testing.T) {
	c, _ := newEnvironmentVMTestClient(t, http.StatusOK, `{}`)
	ctx := context.Background()

	_, err := c.CreateVirtualMachineGroup(ctx, "", 1, "g")
	assert.Error(t, err, "empty project")
	_, err = c.CreateVirtualMachineGroup(ctx, "p", 0, "g")
	assert.Error(t, err, "environment id")
	_, err = c.CreateVirtualMachineGroup(ctx, "p", 1, "")
	assert.Error(t, err, "empty name")
	_, err = c.GetVirtualMachineGroup(ctx, "p", 1, 0)
	assert.Error(t, err, "group id")
	assert.Error(t, c.DeleteVirtualMachineResource(ctx, "p", 1, -1), "resource id")
}

func TestEnvironmentVMClient_TheServicesMissingObjectAnswersAreNotFound(t *testing.T) {
	c, _ := newEnvironmentVMTestClient(t, http.StatusInternalServerError, environmentVMNotFoundBody)

	_, err := c.GetVirtualMachineGroup(context.Background(), "proj", 3, 7)
	require.Error(t, err)
	assert.True(t, IsNotFound(err), "the service answers a missing group with 500 and a type key: %v", err)
	assert.False(t, IsPoolNotConfigured(err))

	notFound, _ := newEnvironmentVMTestClient(t, http.StatusNotFound, `{"message":"gone"}`)
	_, err = notFound.GetVirtualMachineGroup(context.Background(), "proj", 3, 7)
	assert.True(t, IsNotFound(err), "a 404 is not found: %v", err)

	other, _ := newEnvironmentVMTestClient(t, http.StatusInternalServerError, `{"message":"boom","typeKey":"SomethingElseException"}`)
	_, err = other.GetVirtualMachineGroup(context.Background(), "proj", 3, 7)
	require.Error(t, err)
	assert.False(t, IsNotFound(err), "any other server error is not 'gone'")
}

func TestEnvironmentVMClient_PoolNotConfigured(t *testing.T) {
	c, _ := newEnvironmentVMTestClient(t, http.StatusInternalServerError,
		`{"message":"Pool is not configured for Enviroment 295.","typeKey":"EnvironmentPoolNotFoundException"}`)

	_, err := c.GetVirtualMachinePool(context.Background(), "proj", 295)
	require.Error(t, err)
	assert.True(t, IsPoolNotConfigured(err), "%v", err)
	assert.False(t, IsNotFound(err), "a missing pool is not a missing machine")
	assert.False(t, IsPoolNotConfigured(nil))
	assert.False(t, IsNotFound(nil))
}

func newTestMachine(name string, tags []string, agentID int) taskagent.VirtualMachineResource {
	return taskagent.VirtualMachineResource{Name: &name, Tags: &tags, Agent: &taskagent.TaskAgent{Id: &agentID}}
}
