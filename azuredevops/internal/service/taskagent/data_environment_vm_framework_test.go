//go:build all || taskagent_environment_vm

package taskagent

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func environmentVMGroupDataConfig(groupID types.Int64, name types.String) environmentVirtualMachineGroupDataModel {
	return environmentVirtualMachineGroupDataModel{
		ID:              types.StringNull(),
		ProjectID:       types.StringValue("proj"),
		EnvironmentID:   types.Int64Value(295),
		GroupID:         groupID,
		Name:            name,
		PoolID:          types.Int64Null(),
		VirtualMachines: types.ListNull(environmentVMMachineObjectType),
	}
}

func readEnvironmentVMGroupDataSource(t *testing.T, fake *environmentVMFake, tasks *azdosdkmocks.MockTaskagentClient, cfg environmentVirtualMachineGroupDataModel) (*datasource.ReadResponse, environmentVirtualMachineGroupDataModel) {
	t.Helper()
	d := &EnvironmentVirtualMachineGroupDataSource{client: &client.AggregatedClient{
		EnvironmentVMClient: fake, TaskAgentClient: tasks, Ctx: context.Background(),
	}}
	config, schemaResp := environmentVMDataConfig(t, d, cfg)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got environmentVirtualMachineGroupDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func environmentVMGroupDataFake() *environmentVMFake {
	return &environmentVMFake{
		getGroup: func(_ string, _ int, groupID int) (*taskagent.VirtualMachineGroup, error) {
			if groupID != 85 {
				return nil, environmentVMNotFoundError()
			}
			return environmentVMGroupAPI(85, "grp"), nil
		},
		groupVMs: func(string, int, int) ([]taskagent.VirtualMachine, error) {
			return []taskagent.VirtualMachine{{Id: converter.Int(4), Tags: &[]string{"web"}, Agent: &taskagent.TaskAgent{Id: converter.Int(2), Name: converter.String("a")}}}, nil
		},
	}
}

func environmentWithResources(refs ...taskagent.EnvironmentResourceReference) *taskagent.EnvironmentInstance {
	return &taskagent.EnvironmentInstance{Id: converter.Int(295), Resources: &refs}
}

func TestEnvironmentVMGroupDataSource_ReadByID(t *testing.T) {
	resp, got := readEnvironmentVMGroupDataSource(t, environmentVMGroupDataFake(), nil,
		environmentVMGroupDataConfig(types.Int64Value(85), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "85", got.ID.ValueString())
	assert.Equal(t, "grp", got.Name.ValueString())
	assert.Equal(t, int64(1046), got.PoolID.ValueInt64())
	require.Len(t, got.VirtualMachines.Elements(), 1)
	assert.Equal(t, types.StringValue("a"), got.VirtualMachines.Elements()[0].(types.Object).Attributes()["agent_name"])
}

func TestEnvironmentVMGroupDataSource_ReadByName(t *testing.T) {
	vm := taskagent.EnvironmentResourceTypeValues.VirtualMachine
	k8s := taskagent.EnvironmentResourceTypeValues.Kubernetes
	tasks := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	tasks.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetEnvironmentByIdArgs) (*taskagent.EnvironmentInstance, error) {
			require.NotNil(t, args.Expands, "the resource references must be requested")
			return environmentWithResources(
				taskagent.EnvironmentResourceReference{Id: converter.Int(3), Name: converter.String("grp"), Type: &k8s},
				taskagent.EnvironmentResourceReference{Id: converter.Int(85), Name: converter.String("grp"), Type: &vm},
			), nil
		},
	)
	resp, got := readEnvironmentVMGroupDataSource(t, environmentVMGroupDataFake(), tasks,
		environmentVMGroupDataConfig(types.Int64Null(), types.StringValue("grp")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, int64(85), got.GroupID.ValueInt64(), "only a virtual machine resource of that name is the group")
}

func TestEnvironmentVMGroupDataSource_NotFoundAndAmbiguous(t *testing.T) {
	vm := taskagent.EnvironmentResourceTypeValues.VirtualMachine

	resp, _ := readEnvironmentVMGroupDataSource(t, environmentVMGroupDataFake(), nil,
		environmentVMGroupDataConfig(types.Int64Value(999), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")

	tasks := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	tasks.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).Return(environmentWithResources(), nil)
	resp, _ = readEnvironmentVMGroupDataSource(t, environmentVMGroupDataFake(), tasks,
		environmentVMGroupDataConfig(types.Int64Null(), types.StringValue("missing")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `"missing"`)

	tasks = azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	tasks.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).Return(environmentWithResources(
		taskagent.EnvironmentResourceReference{Id: converter.Int(1), Name: converter.String("dup"), Type: &vm},
		taskagent.EnvironmentResourceReference{Id: converter.Int(2), Name: converter.String("dup"), Type: &vm},
	), nil)
	resp, _ = readEnvironmentVMGroupDataSource(t, environmentVMGroupDataFake(), tasks,
		environmentVMGroupDataConfig(types.Int64Null(), types.StringValue("dup")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "group_id")

	failing := &environmentVMFake{getGroup: func(string, int, int) (*taskagent.VirtualMachineGroup, error) {
		return nil, errors.New("boom")
	}}
	resp, _ = readEnvironmentVMGroupDataSource(t, failing, nil, environmentVMGroupDataConfig(types.Int64Value(85), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError(), "an unexpected error is not reported as 'not found'")
	assert.NotContains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func environmentVMDataConfigModel(resourceID types.Int64, name types.String) environmentResourceVirtualMachineDataModel {
	return environmentResourceVirtualMachineDataModel{
		ID: types.StringNull(), ProjectID: types.StringValue("proj"), EnvironmentID: types.Int64Value(295),
		ResourceID: resourceID, Name: name, AgentID: types.Int64Null(), AgentName: types.StringNull(), AgentVersion: types.StringNull(),
		Tags: types.SetNull(types.StringType), PoolID: types.Int64Null(),
	}
}

func readEnvironmentVMDataSource(t *testing.T, fake *environmentVMFake, cfg environmentResourceVirtualMachineDataModel) (*datasource.ReadResponse, environmentResourceVirtualMachineDataModel) {
	t.Helper()
	d := &EnvironmentResourceVirtualMachineDataSource{client: environmentVMAggregated(fake)}
	config, schemaResp := environmentVMDataConfig(t, d, cfg)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got environmentResourceVirtualMachineDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestEnvironmentVMDataSource_FindsByIDAndByName(t *testing.T) {
	fake := &environmentVMFake{
		listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) {
			return []taskagent.VirtualMachineResource{
				environmentVMMachineAPI(5, "a", 1),
				environmentVMMachineAPI(7, "vm", 12, "web"),
			}, nil
		},
		pool: environmentVMPoolAPI,
	}
	for name, cfg := range map[string]environmentResourceVirtualMachineDataModel{
		"by id":   environmentVMDataConfigModel(types.Int64Value(7), types.StringNull()),
		"by name": environmentVMDataConfigModel(types.Int64Null(), types.StringValue("vm")),
	} {
		t.Run(name, func(t *testing.T) {
			resp, got := readEnvironmentVMDataSource(t, fake, cfg)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "7", got.ID.ValueString())
			assert.Equal(t, int64(7), got.ResourceID.ValueInt64())
			assert.Equal(t, "vm", got.Name.ValueString())
			assert.Equal(t, int64(12), got.AgentID.ValueInt64())
			assert.Equal(t, "vm", got.AgentName.ValueString())
			assert.Equal(t, "2.220.0", got.AgentVersion.ValueString())
			assert.True(t, got.Tags.Equal(environmentVMTagSetOf("web")))
			assert.Equal(t, int64(1046), got.PoolID.ValueInt64())
		})
	}
}

func TestEnvironmentVMDataSource_PoolNotConfiguredIsNull(t *testing.T) {
	fake := &environmentVMFake{listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) {
		return []taskagent.VirtualMachineResource{environmentVMMachineAPI(7, "vm", 12)}, nil
	}}
	resp, got := readEnvironmentVMDataSource(t, fake, environmentVMDataConfigModel(types.Int64Value(7), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.PoolID.IsNull())
}

func TestEnvironmentVMDataSource_Failures(t *testing.T) {
	listing := func(machines ...taskagent.VirtualMachineResource) *environmentVMFake {
		return &environmentVMFake{listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) { return machines, nil }}
	}

	resp, _ := readEnvironmentVMDataSource(t, listing(), environmentVMDataConfigModel(types.Int64Null(), types.StringValue("vm")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")

	resp, _ = readEnvironmentVMDataSource(t,
		listing(environmentVMMachineAPI(1, "dup", 1), environmentVMMachineAPI(2, "dup", 2)),
		environmentVMDataConfigModel(types.Int64Null(), types.StringValue("dup")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "resource_id")

	gone := &environmentVMFake{listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) {
		return nil, azuredevopsEnvironmentGone()
	}}
	resp, _ = readEnvironmentVMDataSource(t, gone, environmentVMDataConfigModel(types.Int64Value(7), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Environment not found")

	boom := &environmentVMFake{listMachines: func(string, int) ([]taskagent.VirtualMachineResource, error) {
		return nil, errors.New("boom")
	}}
	resp, _ = readEnvironmentVMDataSource(t, boom, environmentVMDataConfigModel(types.Int64Value(7), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.NotContains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func readAgentCloudTypes(t *testing.T, tasks *azdosdkmocks.MockTaskagentClient) (*datasource.ReadResponse, agentCloudTypesDataModel) {
	t.Helper()
	d := &AgentCloudTypesDataSource{client: &client.AggregatedClient{TaskAgentClient: tasks, Ctx: context.Background()}}
	config, schemaResp := environmentVMDataConfig(t, d, agentCloudTypesDataModel{ID: types.StringNull(), CloudTypes: nil})
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got agentCloudTypesDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestAgentCloudTypesDataSource_EmptyList(t *testing.T) {
	tasks := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	tasks.EXPECT().GetAgentCloudTypes(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentCloudType{}, nil)
	resp, got := readAgentCloudTypes(t, tasks)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, agentCloudTypesID, got.ID.ValueString())
	assert.Empty(t, got.CloudTypes)
}

func TestAgentCloudTypesDataSource_FlattensTypesAndInputs(t *testing.T) {
	mode := forminput.InputMode("textBox")
	dataType := forminput.InputDataType("number")
	minValue := big.NewFloat(1.5)
	tasks := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	tasks.EXPECT().GetAgentCloudTypes(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentCloudType{
		{Name: converter.String("zeta"), DisplayName: converter.String("Zeta cloud")},
		{
			Name:        converter.String("alpha"),
			DisplayName: converter.String("Alpha cloud"),
			InputDescriptors: &[]forminput.InputDescriptor{{
				Id:                 converter.String("region"),
				Name:               converter.String("Region"),
				InputMode:          &mode,
				IsConfidential:     converter.Bool(false),
				DependencyInputIds: &[]string{"subscription"},
				Validation: &forminput.InputValidation{
					DataType: &dataType, IsRequired: converter.Bool(true),
					MinLength: converter.Int(2), MinValue: minValue,
				},
				Values: &forminput.InputValues{
					DefaultValue: converter.String("east"),
					PossibleValues: &[]forminput.InputValue{
						{Value: converter.String("east"), DisplayValue: converter.String("East")},
					},
				},
			}, {Id: converter.String("bare")}},
		},
	}, nil)
	resp, got := readAgentCloudTypes(t, tasks)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, got.CloudTypes, 2)
	assert.Equal(t, "alpha", got.CloudTypes[0].Name.ValueString(), "types are ordered by name")
	assert.Equal(t, "Zeta cloud", got.CloudTypes[1].DisplayName.ValueString())
	assert.Empty(t, got.CloudTypes[1].InputDescriptors)

	inputs := got.CloudTypes[0].InputDescriptors
	require.Len(t, inputs, 2)
	assert.Equal(t, "region", inputs[0].ID.ValueString())
	assert.Equal(t, "textBox", inputs[0].InputMode.ValueString())
	assert.Equal(t, []types.String{types.StringValue("subscription")}, inputs[0].DependencyInputIDs)
	require.NotNil(t, inputs[0].Validation)
	assert.Equal(t, "number", inputs[0].Validation.DataType.ValueString())
	assert.True(t, inputs[0].Validation.IsRequired.ValueBool())
	assert.Equal(t, int64(2), inputs[0].Validation.MinLength.ValueInt64())
	assert.Equal(t, "1.5", inputs[0].Validation.MinValue.ValueString())
	assert.True(t, inputs[0].Validation.MaxLength.IsNull())
	assert.Equal(t, "east", inputs[0].DefaultValue.ValueString())
	require.Len(t, inputs[0].PossibleValues, 1)
	assert.Equal(t, "East", inputs[0].PossibleValues[0].DisplayValue.ValueString())

	assert.Nil(t, inputs[1].Validation, "an input without validation has a null validation object")
	assert.True(t, inputs[1].InputMode.IsNull())
}

func TestAgentCloudTypesDataSource_ListErrorIsReported(t *testing.T) {
	tasks := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	tasks.EXPECT().GetAgentCloudTypes(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := readAgentCloudTypes(t, tasks)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
