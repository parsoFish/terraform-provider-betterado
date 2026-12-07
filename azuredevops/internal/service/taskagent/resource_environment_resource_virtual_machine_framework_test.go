//go:build all || taskagent_environment_vm

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newEnvironmentVMResource(fake *environmentVMFake) *EnvironmentResourceVirtualMachineResource {
	return &EnvironmentResourceVirtualMachineResource{
		client:         environmentVMAggregated(fake),
		settleInterval: environmentVMFastSettle.interval,
		settleTimeout:  environmentVMFastSettle.timeout,
	}
}

func environmentVMTagSetOf(tags ...string) types.Set {
	elems := make([]attr.Value, len(tags))
	for i, tag := range tags {
		elems[i] = types.StringValue(tag)
	}
	return types.SetValueMust(types.StringType, elems)
}

func environmentVMMachinePlan(name string, tags types.Set) environmentResourceVirtualMachineModel {
	return environmentResourceVirtualMachineModel{
		ID:            types.StringUnknown(),
		ProjectID:     types.StringValue("proj"),
		EnvironmentID: types.Int64Value(295),
		Name:          types.StringValue(name),
		AgentVersion:  types.StringValue("2.220.0"),
		AgentName:     types.StringUnknown(),
		AgentOS:       types.StringUnknown(),
		AgentID:       types.Int64Unknown(),
		Tags:          tags,
		PoolID:        types.Int64Unknown(),
	}
}

func environmentVMMachineAPI(id int, name string, agentID int, tags ...string) taskagent.VirtualMachineResource {
	return taskagent.VirtualMachineResource{
		Id:    converter.Int(id),
		Name:  converter.String(name),
		Tags:  &tags,
		Agent: &taskagent.TaskAgent{Id: converter.Int(agentID), Name: converter.String(name), Version: converter.String("2.220.0")},
	}
}

func environmentVMPoolAPI(string, int) (*taskagent.TaskAgentPoolReference, error) {
	return &taskagent.TaskAgentPoolReference{Id: converter.Int(1046)}, nil
}

func environmentVMMachineCreate(t *testing.T, r *EnvironmentResourceVirtualMachineResource, plan environmentResourceVirtualMachineModel) (*resource.CreateResponse, environmentResourceVirtualMachineModel) {
	t.Helper()
	schemaResp := environmentVMResourceSchema(t, r)
	planState := environmentVMSchemaState(t, r, plan)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: planState.Raw}}, resp)
	var got environmentResourceVirtualMachineModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestEnvironmentVMResource_Create_SendsNameTagsAndTheAgentRegistration(t *testing.T) {
	var sent taskagent.VirtualMachineResource
	fake := &environmentVMFake{
		createMachine: func(_ string, _ int, machine taskagent.VirtualMachineResource) (*taskagent.VirtualMachineResource, error) {
			sent = machine
			created := environmentVMMachineAPI(7, *machine.Name, 12, "web", "prod")
			return &created, nil
		},
		listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) {
			return []taskagent.VirtualMachineResource{environmentVMMachineAPI(7, "vm", 12, "web", "prod")}, nil
		},
		pool: environmentVMPoolAPI,
	}
	plan := environmentVMMachinePlan("vm", environmentVMTagSetOf("web", "prod"))
	plan.AgentName = types.StringValue("build-vm")
	plan.AgentOS = types.StringValue("Linux 6.1")
	resp, got := environmentVMMachineCreate(t, newEnvironmentVMResource(fake), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "vm", *sent.Name)
	assert.Equal(t, []string{"prod", "web"}, *sent.Tags)
	assert.Equal(t, "2.220.0", *sent.Agent.Version)
	assert.Equal(t, "build-vm", *sent.Agent.Name)
	assert.Equal(t, "Linux 6.1", *sent.Agent.OsDescription)
	assert.Nil(t, sent.Agent.Id, "the agent is registered by the service, not referenced")
	assert.Equal(t, "7", got.ID.ValueString())
	assert.Equal(t, int64(12), got.AgentID.ValueInt64())
	assert.Equal(t, "2.220.0", got.AgentVersion.ValueString())
	assert.Equal(t, int64(1046), got.PoolID.ValueInt64())
	assert.True(t, got.Tags.Equal(environmentVMTagSetOf("web", "prod")))
}

func TestEnvironmentVMResource_Create_WaitsForAStaleReadToCatchUp(t *testing.T) {
	reads := 0
	fake := &environmentVMFake{
		createMachine: func(_ string, _ int, machine taskagent.VirtualMachineResource) (*taskagent.VirtualMachineResource, error) {
			created := environmentVMMachineAPI(7, *machine.Name, 12, "web")
			return &created, nil
		},
		listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) {
			reads++
			switch {
			case reads <= 2:
				return nil, nil // not indexed yet
			case reads == 3:
				return []taskagent.VirtualMachineResource{environmentVMMachineAPI(7, "vm", 12)}, nil // old tags
			}
			return []taskagent.VirtualMachineResource{environmentVMMachineAPI(7, "vm", 12, "web")}, nil
		},
		pool: environmentVMPoolAPI,
	}
	resp, got := environmentVMMachineCreate(t, newEnvironmentVMResource(fake), environmentVMMachinePlan("vm", environmentVMTagSetOf("web")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, 4, reads, "the read was repeated until it showed the written tags")
	assert.True(t, got.Tags.Equal(environmentVMTagSetOf("web")))
}

func TestEnvironmentVMResource_Create_TimeoutKeepsTheMachineTracked(t *testing.T) {
	fake := &environmentVMFake{
		createMachine: func(_ string, _ int, machine taskagent.VirtualMachineResource) (*taskagent.VirtualMachineResource, error) {
			created := environmentVMMachineAPI(7, *machine.Name, 12)
			return &created, nil
		},
		listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) { return nil, nil },
	}
	r := newEnvironmentVMResource(fake)
	r.settleTimeout = 20 * time.Millisecond
	resp, got := environmentVMMachineCreate(t, r, environmentVMMachinePlan("vm", environmentVMTagSetOf()))

	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "7", got.ID.ValueString(), "the created machine is saved, so Terraform can destroy it")
	assert.False(t, got.PoolID.IsUnknown(), "no unknown value reaches the state")
	assert.False(t, got.AgentID.IsUnknown())
	assert.False(t, got.AgentOS.IsUnknown(), "an attribute the service did not report is null, not unknown")
}

func TestEnvironmentVMResource_Create_FailureSavesNothing(t *testing.T) {
	fake := &environmentVMFake{
		createMachine: func(string, int, taskagent.VirtualMachineResource) (*taskagent.VirtualMachineResource, error) {
			return nil, errors.New("an agent is required")
		},
	}
	resp, _ := environmentVMMachineCreate(t, newEnvironmentVMResource(fake), environmentVMMachinePlan("vm", environmentVMTagSetOf()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "an agent is required")
	assert.True(t, resp.State.Raw.IsNull())
}

func environmentVMMachineState() environmentResourceVirtualMachineModel {
	state := environmentVMMachinePlan("vm", environmentVMTagSetOf("web"))
	state.ID = types.StringValue("7")
	state.AgentID = types.Int64Value(12)
	state.AgentName = types.StringValue("vm")
	state.AgentOS = types.StringNull()
	state.PoolID = types.Int64Value(1046)
	return state
}

func TestEnvironmentVMResource_Update_ChangesTagsAndWaitsForTheRead(t *testing.T) {
	reads := 0
	var sentTags []string
	var sentAgent taskagent.TaskAgent
	fake := &environmentVMFake{
		updateTags: func(_ string, _ int, resourceID int, name string, tags []string, agent taskagent.TaskAgent) (*taskagent.VirtualMachineResource, error) {
			assert.Equal(t, 7, resourceID)
			sentTags = tags
			sentAgent = agent
			assert.Equal(t, "vm", name, "the update names the machine")
			updated := environmentVMMachineAPI(7, "vm", 12, tags...)
			return &updated, nil
		},
		listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) {
			reads++
			if reads <= 2 {
				return []taskagent.VirtualMachineResource{environmentVMMachineAPI(7, "vm", 12, "web")}, nil // stale
			}
			return []taskagent.VirtualMachineResource{environmentVMMachineAPI(7, "vm", 12, "db", "web")}, nil
		},
		pool: environmentVMPoolAPI,
	}
	r := newEnvironmentVMResource(fake)
	schemaResp := environmentVMResourceSchema(t, r)
	prior := environmentVMSchemaState(t, r, environmentVMMachineState())
	plan := environmentVMMachineState()
	plan.Tags = environmentVMTagSetOf("web", "db")
	planState := environmentVMSchemaState(t, r, plan)

	resp := &resource.UpdateResponse{State: prior}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: planState.Raw},
		State: prior,
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got environmentResourceVirtualMachineModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, []string{"db", "web"}, sentTags)
	assert.Equal(t, 12, *sentAgent.Id, "the registered agent is sent with the update")
	assert.Equal(t, "vm", *sentAgent.Name)
	assert.Equal(t, "2.220.0", *sentAgent.Version)
	assert.True(t, got.Tags.Equal(environmentVMTagSetOf("web", "db")))
	assert.Equal(t, 3, reads, "state is built only from a read that shows the new tags")
}

func environmentVMMachineRead(t *testing.T, fake *environmentVMFake) (*resource.ReadResponse, environmentResourceVirtualMachineModel) {
	t.Helper()
	r := newEnvironmentVMResource(fake)
	prior := environmentVMSchemaState(t, r, environmentVMMachineState())
	resp := &resource.ReadResponse{State: prior}
	r.Read(context.Background(), resource.ReadRequest{State: prior}, resp)
	var got environmentResourceVirtualMachineModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestEnvironmentVMResource_Read(t *testing.T) {
	list := func(machines ...taskagent.VirtualMachineResource) func(string, int) ([]taskagent.VirtualMachineResource, error) {
		return func(string, int) ([]taskagent.VirtualMachineResource, error) { return machines, nil }
	}

	t.Run("reads tags, agent and the environment's pool", func(t *testing.T) {
		resp, got := environmentVMMachineRead(t, &environmentVMFake{
			listMachines: list(environmentVMMachineAPI(5, "other", 1), environmentVMMachineAPI(7, "vm", 12, "db")),
			pool:         environmentVMPoolAPI,
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, got.Tags.Equal(environmentVMTagSetOf("db")), "drift in tags is read back")
		assert.Equal(t, int64(1046), got.PoolID.ValueInt64())
	})

	t.Run("an environment without a pool has a null pool_id", func(t *testing.T) {
		resp, got := environmentVMMachineRead(t, &environmentVMFake{
			listMachines: list(environmentVMMachineAPI(7, "vm", 12)),
			// pool unset: the fake answers EnvironmentPoolNotFoundException
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, got.PoolID.IsNull())
	})

	t.Run("a machine missing from the list leaves the state", func(t *testing.T) {
		resp, _ := environmentVMMachineRead(t, &environmentVMFake{listMachines: list(environmentVMMachineAPI(5, "other", 1))})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("a deleted environment leaves the state", func(t *testing.T) {
		resp, _ := environmentVMMachineRead(t, &environmentVMFake{
			listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) {
				return nil, azuredevopsEnvironmentGone()
			},
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("other errors are reported and the state is kept", func(t *testing.T) {
		resp, _ := environmentVMMachineRead(t, &environmentVMFake{
			listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) { return nil, errors.New("boom") },
		})
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())

		resp, _ = environmentVMMachineRead(t, &environmentVMFake{
			listMachines: list(environmentVMMachineAPI(7, "vm", 12)),
			pool:         func(string, int) (*taskagent.TaskAgentPoolReference, error) { return nil, errors.New("pool boom") },
		})
		require.True(t, resp.Diagnostics.HasError(), "a pool failure other than 'not configured' is not swallowed")
	})
}

func TestEnvironmentVMResource_Delete_WaitsUntilTheMachineIsGone(t *testing.T) {
	reads := 0
	fake := &environmentVMFake{
		deleteMachine: func(string, int, int) error { return nil },
		listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) {
			reads++
			if reads <= 2 {
				return []taskagent.VirtualMachineResource{environmentVMMachineAPI(7, "vm", 12)}, nil
			}
			return nil, nil
		},
	}
	r := newEnvironmentVMResource(fake)
	state := environmentVMSchemaState(t, r, environmentVMMachineState())
	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 3, reads)

	failing := newEnvironmentVMResource(&environmentVMFake{deleteMachine: func(string, int, int) error { return errors.New("denied") }})
	resp = &resource.DeleteResponse{State: state}
	failing.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestEnvironmentVMTagsFromSet(t *testing.T) {
	tags, diags := environmentVMTagsFromSet(context.Background(), environmentVMTagSetOf("b", "a"))
	require.False(t, diags.HasError())
	assert.Equal(t, []string{"a", "b"}, tags, "tags are sent in a stable order")

	for _, none := range []types.Set{types.SetNull(types.StringType), types.SetUnknown(types.StringType)} {
		tags, diags = environmentVMTagsFromSet(context.Background(), none)
		require.False(t, diags.HasError())
		assert.Equal(t, []string{}, tags, "no tags is an empty list, never nil")
	}
}

func TestEnvironmentVMAgentVersionValidator(t *testing.T) {
	check := func(version string) bool {
		resp := &validator.StringResponse{}
		environmentVMAgentVersionValidator().ValidateString(context.Background(),
			validator.StringRequest{ConfigValue: types.StringValue(version)}, resp)
		return !resp.Diagnostics.HasError()
	}
	for _, ok := range []string{"2.220.0", "3.232.1", "2.102.0-beta.1"} {
		assert.True(t, check(ok), "%q is accepted by the service", ok)
	}
	for _, bad := range []string{"", "2.220", "2.220.0.0", "3.232.0.0-3.232.0", "v2.220.0", "latest", "2.x.0"} {
		assert.False(t, check(bad), "%q is refused by the service", bad)
	}
}
