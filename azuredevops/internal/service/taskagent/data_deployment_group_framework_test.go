//go:build all || deployment_group

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func deploymentGroupDataSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	NewDeploymentGroupDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func deploymentGroupNullDataModel() deploymentGroupDataModel {
	return deploymentGroupDataModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Name: types.StringNull(),
		DeploymentGroupID: types.Int64Null(), Description: types.StringNull(), PoolID: types.Int64Null(),
		MachineCount: types.Int64Null(), MachineTags: types.SetNull(types.StringType),
		ProjectName: types.StringNull(), PoolName: types.StringNull(), PoolIsHosted: types.BoolNull(),
		PoolIsLegacy: types.BoolNull(), PoolType: types.StringNull(), PoolOptions: types.StringNull(),
		PoolScope: types.StringNull(), PoolSize: types.Int64Null(),
	}
}

func deploymentGroupDataConfig(t *testing.T, m deploymentGroupDataModel) tfsdk.Config {
	t.Helper()
	s := deploymentGroupDataSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func runDeploymentGroupDataSource(t *testing.T, agent *azdosdkmocks.MockTaskagentClient, cfg deploymentGroupDataModel) (*datasource.ReadResponse, deploymentGroupDataModel) {
	t.Helper()
	d := &DeploymentGroupDataSource{client: &client.AggregatedClient{TaskAgentClient: agent, Ctx: context.Background()}}
	s := deploymentGroupDataSchema(t).Schema
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: deploymentGroupDataConfig(t, cfg)}, resp)
	var state deploymentGroupDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func deploymentGroupDataByName(name string) deploymentGroupDataModel {
	m := deploymentGroupNullDataModel()
	m.ProjectID = types.StringValue(deploymentGroupTestProjectID.String())
	m.Name = types.StringValue(name)
	return m
}

func deploymentGroupDataByID(id int64) deploymentGroupDataModel {
	m := deploymentGroupNullDataModel()
	m.ProjectID = types.StringValue(deploymentGroupTestProjectID.String())
	m.DeploymentGroupID = types.Int64Value(id)
	return m
}

func TestDeploymentGroupDataSource_Schema(t *testing.T) {
	attrs := deploymentGroupDataSchema(t).Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	for _, name := range []string{"name", "deployment_group_id"} {
		assert.True(t, attrs[name].IsOptional() && attrs[name].IsComputed(), "%s is a lookup key and an output", name)
	}
	for _, name := range []string{
		"id", "description", "pool_id", "machine_count", "machine_tags", "project_name", "pool_name",
		"pool_is_hosted", "pool_is_legacy", "pool_type", "pool_options", "pool_scope", "pool_size",
	} {
		a, ok := attrs[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%q must be computed only", name)
	}
}

func TestDeploymentGroupDataSource_ConfigValidators_ExactlyOneOfNameAndID(t *testing.T) {
	d := NewDeploymentGroupDataSource().(*DeploymentGroupDataSource)
	errorsFor := func(m deploymentGroupDataModel) int {
		n := 0
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: deploymentGroupDataConfig(t, m)}, resp)
			n += len(resp.Diagnostics.Errors())
		}
		return n
	}
	assert.Zero(t, errorsFor(deploymentGroupDataByName("g")))
	assert.Zero(t, errorsFor(deploymentGroupDataByID(7)))

	both := deploymentGroupDataByName("g")
	both.DeploymentGroupID = types.Int64Value(7)
	assert.NotZero(t, errorsFor(both))
	neither := deploymentGroupNullDataModel()
	neither.ProjectID = types.StringValue("p")
	assert.NotZero(t, errorsFor(neither))
}

func TestDeploymentGroupDataSource_Name_MustNotBeBlank(t *testing.T) {
	a, ok := deploymentGroupDataSchema(t).Schema.Attributes["name"].(dschema.StringAttribute)
	require.True(t, ok)
	for value, wantErrors := range map[string]int{"web servers": 0, "": 1, "  ": 1} {
		count := 0
		for _, v := range a.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			count += len(resp.Diagnostics.Errors())
		}
		assert.Equal(t, wantErrors, count, "name %q", value)
	}
}

func TestDeploymentGroupDataSource_Read_ByName_ExposesEverything(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	var got taskagent.GetDeploymentGroupsArgs
	agent.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.GetDeploymentGroupsArgs) (*taskagent.GetDeploymentGroupsResponseValue, error) {
			got = a
			return &taskagent.GetDeploymentGroupsResponseValue{Value: []taskagent.DeploymentGroup{
				*deploymentGroupAPI("g-other", "x"),
				*deploymentGroupAPI("g", "the group", "web", "db"),
			}}, nil
		},
	)

	resp, state := runDeploymentGroupDataSource(t, agent, deploymentGroupDataByName("g"))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "g", *got.Name)
	require.NotNil(t, got.Expand)
	assert.Equal(t, taskagent.DeploymentGroupExpandsValues.Tags, *got.Expand)
	assert.Equal(t, "91", state.ID.ValueString())
	assert.Equal(t, int64(91), state.DeploymentGroupID.ValueInt64())
	assert.Equal(t, "g", state.Name.ValueString())
	assert.Equal(t, "the group", state.Description.ValueString())
	assert.ElementsMatch(t, []attr.Value{types.StringValue("web"), types.StringValue("db")}, state.MachineTags.Elements())
	assert.Equal(t, "Contoso Web", state.ProjectName.ValueString())
	assert.Equal(t, int64(14), state.PoolID.ValueInt64())
	assert.Equal(t, "pool-g", state.PoolName.ValueString())
	assert.False(t, state.PoolIsHosted.IsNull())
	assert.False(t, state.PoolIsLegacy.IsNull())
	assert.Equal(t, "deployment", state.PoolType.ValueString())
	assert.Equal(t, "none", state.PoolOptions.ValueString())
	assert.Equal(t, deploymentGroupTestPoolScope.String(), state.PoolScope.ValueString())
	assert.Equal(t, int64(4), state.PoolSize.ValueInt64())
	assert.Equal(t, int64(2), state.MachineCount.ValueInt64())
}

func TestDeploymentGroupDataSource_Read_ByName_WalksContinuationPages(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	gomock.InOrder(
		agent.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).Return(&taskagent.GetDeploymentGroupsResponseValue{
			Value: []taskagent.DeploymentGroup{*deploymentGroupAPI("g-1", "x")}, ContinuationToken: "next",
		}, nil),
		agent.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a taskagent.GetDeploymentGroupsArgs) (*taskagent.GetDeploymentGroupsResponseValue, error) {
				require.NotNil(t, a.ContinuationToken)
				assert.Equal(t, "next", *a.ContinuationToken)
				return &taskagent.GetDeploymentGroupsResponseValue{Value: []taskagent.DeploymentGroup{*deploymentGroupAPI("g", "d")}}, nil
			},
		),
	)
	resp, state := runDeploymentGroupDataSource(t, agent, deploymentGroupDataByName("g"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "g", state.Name.ValueString())
}

func TestDeploymentGroupDataSource_Read_ByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	agent := azdosdkmocks.NewMockTaskagentClient(ctrl)
	var got taskagent.GetDeploymentGroupArgs
	agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a taskagent.GetDeploymentGroupArgs) (*taskagent.DeploymentGroup, error) {
			got = a
			return deploymentGroupAPI("g", "d"), nil
		},
	)

	resp, state := runDeploymentGroupDataSource(t, agent, deploymentGroupDataByID(91))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, 91, *got.DeploymentGroupId)
	require.NotNil(t, got.Expand)
	assert.Equal(t, "g", state.Name.ValueString())
	assert.Empty(t, state.MachineTags.Elements())
	assert.False(t, state.MachineTags.IsNull())
}

func TestDeploymentGroupDataSource_Read_Errors(t *testing.T) {
	t.Run("unknown id", func(t *testing.T) {
		agent := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(nil, deploymentGroupNotFound())
		resp, _ := runDeploymentGroupDataSource(t, agent, deploymentGroupDataByID(5))
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Deployment group not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("id lookup failure is returned", func(t *testing.T) {
		agent := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
		agent.EXPECT().GetDeploymentGroup(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
		resp, _ := runDeploymentGroupDataSource(t, agent, deploymentGroupDataByID(5))
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Error reading deployment group", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("no group of that name, a prefix match does not count", func(t *testing.T) {
		agent := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
		agent.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).Return(&taskagent.GetDeploymentGroupsResponseValue{
			Value: []taskagent.DeploymentGroup{*deploymentGroupAPI("g-longer", "x")},
		}, nil)
		resp, _ := runDeploymentGroupDataSource(t, agent, deploymentGroupDataByName("g"))
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Deployment group not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("two groups of that name", func(t *testing.T) {
		agent := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
		agent.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).Return(&taskagent.GetDeploymentGroupsResponseValue{
			Value: []taskagent.DeploymentGroup{*deploymentGroupAPI("g", "a"), *deploymentGroupAPI("g", "b")},
		}, nil)
		resp, _ := runDeploymentGroupDataSource(t, agent, deploymentGroupDataByName("g"))
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Multiple deployment groups found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("list failure is returned", func(t *testing.T) {
		agent := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
		agent.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
		resp, _ := runDeploymentGroupDataSource(t, agent, deploymentGroupDataByName("g"))
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Error reading deployment groups", resp.Diagnostics.Errors()[0].Summary())
	})
}
