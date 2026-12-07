//go:build all || taskagent_environment_vm

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newEnvironmentVMGroupResource(fake *environmentVMFake) *EnvironmentVirtualMachineGroupResource {
	return &EnvironmentVirtualMachineGroupResource{
		client:         environmentVMAggregated(fake),
		settleInterval: environmentVMFastSettle.interval,
		settleTimeout:  environmentVMFastSettle.timeout,
	}
}

func environmentVMGroupPlan(name string) environmentVirtualMachineGroupModel {
	return environmentVirtualMachineGroupModel{
		ID:              types.StringUnknown(),
		ProjectID:       types.StringValue("proj"),
		EnvironmentID:   types.Int64Value(295),
		Name:            types.StringValue(name),
		PoolID:          types.Int64Unknown(),
		VirtualMachines: types.ListUnknown(environmentVMMachineObjectType),
	}
}

func environmentVMGroupAPI(id int, name string) *taskagent.VirtualMachineGroup {
	return &taskagent.VirtualMachineGroup{
		Id:                   converter.Int(id),
		Name:                 converter.String(name),
		PoolId:               converter.Int(1046),
		EnvironmentReference: &taskagent.EnvironmentReference{Id: converter.Int(295)},
	}
}

func environmentVMGroupCreate(t *testing.T, r *EnvironmentVirtualMachineGroupResource, plan environmentVirtualMachineGroupModel) (*resource.CreateResponse, environmentVirtualMachineGroupModel) {
	t.Helper()
	schemaResp := environmentVMResourceSchema(t, r)
	planState := environmentVMSchemaState(t, r, plan)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: planState.Raw}}, resp)
	var got environmentVirtualMachineGroupModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestEnvironmentVMGroup_Create_BuildsStateFromTheWrite(t *testing.T) {
	var posted string
	fake := &environmentVMFake{
		createGroup: func(project string, environmentID int, name string) (*taskagent.VirtualMachineGroup, error) {
			posted = project + "/" + name
			assert.Equal(t, 295, environmentID)
			return environmentVMGroupAPI(85, name), nil
		},
		getGroup: func(string, int, int) (*taskagent.VirtualMachineGroup, error) {
			return environmentVMGroupAPI(85, "grp"), nil
		},
	}
	resp, got := environmentVMGroupCreate(t, newEnvironmentVMGroupResource(fake), environmentVMGroupPlan("grp"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "proj/grp", posted)
	assert.Equal(t, "85", got.ID.ValueString())
	assert.Equal(t, int64(1046), got.PoolID.ValueInt64())
	assert.False(t, got.VirtualMachines.IsUnknown(), "no computed value is left unknown after apply")
	assert.Empty(t, got.VirtualMachines.Elements())
}

func TestEnvironmentVMGroup_Create_WaitsForAStaleReadToCatchUp(t *testing.T) {
	reads := 0
	fake := &environmentVMFake{
		createGroup: func(_ string, _ int, name string) (*taskagent.VirtualMachineGroup, error) {
			created := environmentVMGroupAPI(85, name)
			created.PoolId = nil // the write's own response omits the pool
			return created, nil
		},
		getGroup: func(string, int, int) (*taskagent.VirtualMachineGroup, error) {
			reads++
			if reads <= 3 {
				return nil, environmentVMNotFoundError() // not indexed yet
			}
			return environmentVMGroupAPI(85, "grp"), nil
		},
	}
	resp, got := environmentVMGroupCreate(t, newEnvironmentVMGroupResource(fake), environmentVMGroupPlan("grp"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, 4, reads, "the read was repeated until the group was visible")
	assert.Equal(t, int64(1046), got.PoolID.ValueInt64(), "pool_id comes from the settled read")
}

func TestEnvironmentVMGroup_Create_TimeoutKeepsTheGroupTracked(t *testing.T) {
	fake := &environmentVMFake{
		createGroup: func(_ string, _ int, name string) (*taskagent.VirtualMachineGroup, error) {
			created := environmentVMGroupAPI(85, name)
			created.PoolId = nil
			return created, nil
		},
		getGroup: func(string, int, int) (*taskagent.VirtualMachineGroup, error) {
			return nil, environmentVMNotFoundError()
		},
	}
	r := newEnvironmentVMGroupResource(fake)
	r.settleTimeout = 20 * time.Millisecond
	resp, got := environmentVMGroupCreate(t, r, environmentVMGroupPlan("grp"))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	assert.Equal(t, "85", got.ID.ValueString(), "the created group is saved, so Terraform can destroy it")
	assert.True(t, got.PoolID.IsNull() || !got.PoolID.IsUnknown(), "no unknown value reaches the state")
}

func TestEnvironmentVMGroup_Create_WriteFailureIsReported(t *testing.T) {
	fake := &environmentVMFake{
		createGroup: func(string, int, string) (*taskagent.VirtualMachineGroup, error) {
			return nil, errors.New("denied")
		},
	}
	resp, _ := environmentVMGroupCreate(t, newEnvironmentVMGroupResource(fake), environmentVMGroupPlan("grp"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
	assert.True(t, resp.State.Raw.IsNull(), "nothing is saved when nothing was created")
}

func environmentVMGroupRead(t *testing.T, fake *environmentVMFake, state environmentVirtualMachineGroupModel) (*resource.ReadResponse, environmentVirtualMachineGroupModel) {
	t.Helper()
	r := newEnvironmentVMGroupResource(fake)
	prior := environmentVMSchemaState(t, r, state)
	resp := &resource.ReadResponse{State: prior}
	r.Read(context.Background(), resource.ReadRequest{State: prior}, resp)
	var got environmentVirtualMachineGroupModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func environmentVMGroupState() environmentVirtualMachineGroupModel {
	state := environmentVMGroupPlan("grp")
	state.ID = types.StringValue("85")
	state.PoolID = types.Int64Value(1046)
	state.VirtualMachines = types.ListValueMust(environmentVMMachineObjectType, nil)
	return state
}

func TestEnvironmentVMGroup_Read_ListsTheMachinesOrderedById(t *testing.T) {
	fake := &environmentVMFake{
		getGroup: func(string, int, int) (*taskagent.VirtualMachineGroup, error) {
			return environmentVMGroupAPI(85, "renamed outside"), nil
		},
		groupVMs: func(string, int, int) ([]taskagent.VirtualMachine, error) {
			return []taskagent.VirtualMachine{
				{Id: converter.Int(9), Tags: &[]string{"db"}, Agent: &taskagent.TaskAgent{Id: converter.Int(3), Name: converter.String("agent-b")}},
				{Id: converter.Int(2), Tags: &[]string{"web", "prod"}},
			}, nil
		},
	}
	resp, got := environmentVMGroupRead(t, fake, environmentVMGroupState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "renamed outside", got.Name.ValueString(), "drift is read back")
	machines := got.VirtualMachines.Elements()
	require.Len(t, machines, 2)
	first := machines[0].(types.Object).Attributes()
	assert.Equal(t, types.Int64Value(2), first["id"])
	assert.Equal(t, types.Int64Null(), first["agent_id"], "a machine without an agent has no agent id")
	assert.Len(t, first["tags"].(types.Set).Elements(), 2)
	second := machines[1].(types.Object).Attributes()
	assert.Equal(t, types.Int64Value(9), second["id"])
	assert.Equal(t, types.Int64Value(3), second["agent_id"])
	assert.Equal(t, types.StringValue("agent-b"), second["agent_name"])
}

func TestEnvironmentVMGroup_Read_GoneRemovesTheResource(t *testing.T) {
	fake := &environmentVMFake{
		getGroup: func(string, int, int) (*taskagent.VirtualMachineGroup, error) {
			return nil, environmentVMNotFoundError()
		},
	}
	resp, _ := environmentVMGroupRead(t, fake, environmentVMGroupState())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a group deleted outside Terraform leaves the state")
}

func TestEnvironmentVMGroup_Read_OtherErrorsAreNotTreatedAsGone(t *testing.T) {
	fake := &environmentVMFake{
		getGroup: func(string, int, int) (*taskagent.VirtualMachineGroup, error) {
			return nil, errors.New("service unavailable")
		},
	}
	resp, _ := environmentVMGroupRead(t, fake, environmentVMGroupState())
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "the state is kept")

	fake = &environmentVMFake{
		getGroup: func(string, int, int) (*taskagent.VirtualMachineGroup, error) {
			return environmentVMGroupAPI(85, "grp"), nil
		},
		groupVMs: func(string, int, int) ([]taskagent.VirtualMachine, error) {
			return nil, errors.New("listing failed")
		},
	}
	resp, _ = environmentVMGroupRead(t, fake, environmentVMGroupState())
	require.True(t, resp.Diagnostics.HasError(), "a failed machine listing is an error, not an empty list")
	assert.False(t, resp.State.Raw.IsNull())
}

func environmentVMGroupDelete(t *testing.T, fake *environmentVMFake) *resource.DeleteResponse {
	t.Helper()
	r := newEnvironmentVMGroupResource(fake)
	state := environmentVMSchemaState(t, r, environmentVMGroupState())
	resp := &resource.DeleteResponse{State: state}
	r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	return resp
}

func TestEnvironmentVMGroup_Delete_WaitsUntilTheGroupIsGone(t *testing.T) {
	reads := 0
	fake := &environmentVMFake{
		deleteGroup: func(project string, environmentID, groupID int) error {
			assert.Equal(t, []any{"proj", 295, 85}, []any{project, environmentID, groupID})
			return nil
		},
		getGroup: func(string, int, int) (*taskagent.VirtualMachineGroup, error) {
			reads++
			if reads <= 2 {
				return environmentVMGroupAPI(85, "grp"), nil // still served
			}
			return nil, environmentVMNotFoundError()
		},
	}
	resp := environmentVMGroupDelete(t, fake)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 3, reads)
}

func TestEnvironmentVMGroup_Delete_AlreadyGoneIsFine_OtherErrorsAreNot(t *testing.T) {
	resp := environmentVMGroupDelete(t, &environmentVMFake{
		deleteGroup: func(string, int, int) error { return environmentVMNotFoundError() },
	})
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	resp = environmentVMGroupDelete(t, &environmentVMFake{
		deleteGroup: func(string, int, int) error { return errors.New("denied") },
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func TestEnvironmentVMParseImportID(t *testing.T) {
	parsed, err := environmentVMParseImportID("proj/295/85")
	require.NoError(t, err)
	assert.Equal(t, environmentVMImportID{project: "proj", environmentID: 295, resourceID: 85}, parsed)

	for _, bad := range []string{"", "proj", "proj/295", "proj/295/85/1", "/295/85", "proj/x/85", "proj/295/y", "proj/0/85", "proj/295/-1"} {
		_, err := environmentVMParseImportID(bad)
		assert.Error(t, err, "%q must be rejected", bad)
	}
}
