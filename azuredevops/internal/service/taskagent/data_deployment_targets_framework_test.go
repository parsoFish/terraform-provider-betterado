//go:build all || data_deployment_targets

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func deploymentTargetsTestConfig(t *testing.T, mutate func(*deploymentTargetsDataModel)) deploymentTargetsDataModel {
	t.Helper()
	cfg := deploymentTargetsDataModel{
		ID:                types.StringNull(),
		ProjectID:         types.StringValue("proj-1"),
		DeploymentGroupID: types.Int64Value(7),
		Tags:              types.SetNull(types.StringType),
		Name:              types.StringNull(),
		PartialNameMatch:  types.BoolNull(),
		AgentStatus:       types.StringNull(),
		AgentJobResult:    types.StringNull(),
		Enabled:           types.BoolNull(),
		Expand:            types.StringNull(),
		PropertyFilters:   types.ListNull(types.StringType),
	}
	if mutate != nil {
		mutate(&cfg)
	}
	return cfg
}

func deploymentTargetsRead(t *testing.T, mock *azdosdkmocks.MockTaskagentClient, cfg deploymentTargetsDataModel) (*datasource.ReadResponse, deploymentTargetsDataModel) {
	t.Helper()
	d := &DeploymentTargetsDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())

	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got deploymentTargetsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func deploymentTargetsMachine(id int, name string, tags ...string) taskagent.DeploymentMachine {
	status := taskagent.TaskAgentStatusValues.Online
	return taskagent.DeploymentMachine{
		Id:   converter.Int(id),
		Tags: &tags,
		Agent: &taskagent.TaskAgent{
			Id:            converter.Int(id + 100),
			Name:          converter.String(name),
			Enabled:       converter.Bool(true),
			Status:        &status,
			OsDescription: converter.String("Linux 6.1"),
			Version:       converter.String("3.248.0"),
		},
		Properties: map[string]interface{}{
			"$type":  "System.Collections.Hashtable",
			"$count": float64(1),
			"Role":   map[string]interface{}{"$type": "System.String", "$value": "web"},
		},
	}
}

func deploymentTargetsBaseArgs() taskagent.GetDeploymentTargetsArgs {
	return taskagent.GetDeploymentTargetsArgs{Project: converter.String("proj-1"), DeploymentGroupId: converter.Int(7)}
}

func TestUnitDeploymentTargetsDataSource_Metadata(t *testing.T) {
	var meta datasource.MetadataResponse
	NewDeploymentTargetsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_deployment_targets", meta.TypeName)
}

func TestUnitDeploymentTargetsDataSource_ReadNoFilters(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetDeploymentTargets(gomock.Any(), deploymentTargetsBaseArgs()).Return(
		&taskagent.GetDeploymentTargetsResponseValue{Value: []taskagent.DeploymentMachine{
			deploymentTargetsMachine(1, "web-01", "web", "prod"),
			deploymentTargetsMachine(2, "web-02"),
		}}, nil,
	)

	resp, got := deploymentTargetsRead(t, mock, deploymentTargetsTestConfig(t, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj-1/7", got.ID.ValueString())
	require.Len(t, got.Targets, 2)
	first := got.Targets[0]
	assert.Equal(t, int64(1), first.ID.ValueInt64())
	assert.Equal(t, int64(101), first.AgentID.ValueInt64())
	assert.Equal(t, "web-01", first.Name.ValueString())
	assert.True(t, first.Enabled.ValueBool())
	assert.Equal(t, "online", first.Status.ValueString())
	assert.Equal(t, "Linux 6.1", first.OsDescription.ValueString())
	assert.Equal(t, "3.248.0", first.AgentVersion.ValueString())
	assert.Len(t, first.Tags.Elements(), 2)
	assert.Equal(t, "web", first.Properties.Elements()["Role"].(types.String).ValueString())
	assert.True(t, first.SystemCapabilities.IsNull())
	assert.Empty(t, got.Targets[1].Tags.Elements(), "a target without tags has an empty set, not null")
}

func TestUnitDeploymentTargetsDataSource_ReadEmptyGroup(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetDeploymentTargets(gomock.Any(), deploymentTargetsBaseArgs()).Return(
		&taskagent.GetDeploymentTargetsResponseValue{Value: nil}, nil,
	)

	resp, got := deploymentTargetsRead(t, mock, deploymentTargetsTestConfig(t, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, got.Targets)
	assert.Empty(t, got.Targets)
}

func TestUnitDeploymentTargetsDataSource_ReadSendsEveryFilter(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)

	want := deploymentTargetsBaseArgs()
	want.Tags = &[]string{"prod", "web"}
	want.Name = converter.String("web-*")
	want.PartialNameMatch = converter.Bool(true)
	statusFilter := taskagent.TaskAgentStatusFilterValues.Online
	want.AgentStatus = &statusFilter
	resultFilter := taskagent.TaskAgentJobResultFilterValues.NeverDeployed
	want.AgentJobResult = &resultFilter
	want.Enabled = converter.Bool(false)
	expand := taskagent.DeploymentTargetExpandsValues.Capabilities
	want.Expand = &expand
	want.PropertyFilters = &[]string{"Role", "Region"}
	mock.EXPECT().GetDeploymentTargets(gomock.Any(), want).Return(&taskagent.GetDeploymentTargetsResponseValue{}, nil)

	tags, _ := types.SetValueFrom(context.Background(), types.StringType, []string{"web", "prod"})
	props, _ := types.ListValueFrom(context.Background(), types.StringType, []string{"Role", "Region"})
	resp, _ := deploymentTargetsRead(t, mock, deploymentTargetsTestConfig(t, func(m *deploymentTargetsDataModel) {
		m.Tags = tags
		m.Name = types.StringValue("web-*")
		m.PartialNameMatch = types.BoolValue(true)
		m.AgentStatus = types.StringValue("online")
		m.AgentJobResult = types.StringValue("neverDeployed")
		m.Enabled = types.BoolValue(false)
		m.Expand = types.StringValue("capabilities")
		m.PropertyFilters = props
	}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitDeploymentTargetsDataSource_ReadCapabilitiesAndLastJob(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	machine := deploymentTargetsMachine(1, "web-01")
	result := taskagent.TaskResultValues.Succeeded
	machine.Agent.LastCompletedRequest = &taskagent.TaskAgentJobRequest{Result: &result}
	machine.Agent.SystemCapabilities = &map[string]string{"Agent.OS": "Linux"}
	machine.Agent.UserCapabilities = &map[string]string{"java": "17"}
	mock.EXPECT().GetDeploymentTargets(gomock.Any(), gomock.Any()).Return(
		&taskagent.GetDeploymentTargetsResponseValue{Value: []taskagent.DeploymentMachine{machine}}, nil,
	)

	resp, got := deploymentTargetsRead(t, mock, deploymentTargetsTestConfig(t, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.Targets, 1)
	assert.Equal(t, "succeeded", got.Targets[0].LastJobResult.ValueString())
	assert.Equal(t, "Linux", got.Targets[0].SystemCapabilities.Elements()["Agent.OS"].(types.String).ValueString())
	assert.Equal(t, "17", got.Targets[0].UserCapabilities.Elements()["java"].(types.String).ValueString())
}

func TestUnitDeploymentTargetsDataSource_ReadFollowsContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	second := deploymentTargetsBaseArgs()
	second.ContinuationToken = converter.String("page-2")
	gomock.InOrder(
		mock.EXPECT().GetDeploymentTargets(gomock.Any(), deploymentTargetsBaseArgs()).Return(
			&taskagent.GetDeploymentTargetsResponseValue{
				Value:             []taskagent.DeploymentMachine{deploymentTargetsMachine(1, "a")},
				ContinuationToken: "page-2",
			}, nil,
		),
		mock.EXPECT().GetDeploymentTargets(gomock.Any(), second).Return(
			&taskagent.GetDeploymentTargetsResponseValue{Value: []taskagent.DeploymentMachine{deploymentTargetsMachine(2, "b")}}, nil,
		),
	)

	resp, got := deploymentTargetsRead(t, mock, deploymentTargetsTestConfig(t, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.Targets, 2)
	assert.Equal(t, "b", got.Targets[1].Name.ValueString())
}

func TestUnitDeploymentTargetsDataSource_ReadRepeatedTokenFails(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetDeploymentTargets(gomock.Any(), gomock.Any()).Return(
		&taskagent.GetDeploymentTargetsResponseValue{ContinuationToken: "same"}, nil,
	).Times(2)

	resp, _ := deploymentTargetsRead(t, mock, deploymentTargetsTestConfig(t, nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "continuation token")
}

func TestUnitDeploymentTargetsDataSource_ReadErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetDeploymentTargets(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := deploymentTargetsRead(t, mock, deploymentTargetsTestConfig(t, nil))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "deployment group 7")
}

func TestUnitDeploymentTargetPropertyStrings(t *testing.T) {
	assert.Nil(t, deploymentTargetPropertyStrings(nil))
	assert.Nil(t, deploymentTargetPropertyStrings("not a map"))
	assert.Nil(t, deploymentTargetPropertyStrings(map[string]interface{}{"$type": "x", "$count": float64(0)}))
	got := deploymentTargetPropertyStrings(map[string]interface{}{
		"$type": "x", "$count": float64(2),
		"Typed": map[string]interface{}{"$type": "System.String", "$value": "v"},
		"Bare":  "plain",
	})
	assert.Equal(t, map[string]string{"Typed": "v", "Bare": "plain"}, got)
}
