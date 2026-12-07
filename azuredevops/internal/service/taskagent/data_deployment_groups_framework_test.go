//go:build all || data_deployment_groups

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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

func deploymentGroupsTestConfig(project string) deploymentGroupsDataModel {
	return deploymentGroupsDataModel{
		ID:               types.StringNull(),
		ProjectID:        types.StringValue(project),
		Name:             types.StringNull(),
		Ids:              types.SetNull(types.Int64Type),
		ActionFilter:     types.StringNull(),
		Expand:           types.StringNull(),
		DeploymentGroups: types.ListNull(types.ObjectType{AttrTypes: deploymentGroupsItemAttrTypes}),
	}
}

func deploymentGroupsTestRead(t *testing.T, mock *azdosdkmocks.MockTaskagentClient, cfg deploymentGroupsDataModel) (*datasource.ReadResponse, deploymentGroupsDataModel) {
	t.Helper()
	d := &DeploymentGroupsDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got deploymentGroupsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func deploymentGroupsTestItem(id int, name string, tags ...string) taskagent.DeploymentGroup {
	item := taskagent.DeploymentGroup{
		Id:           converter.Int(id),
		Name:         converter.String(name),
		Description:  converter.String("desc " + name),
		Pool:         &taskagent.TaskAgentPoolReference{Id: converter.Int(id + 1000)},
		MachineCount: converter.Int(2),
	}
	if len(tags) > 0 {
		item.MachineTags = &tags
	}
	return item
}

func deploymentGroupsTestObjects(t *testing.T, got deploymentGroupsDataModel) []map[string]attr.Value {
	t.Helper()
	out := []map[string]attr.Value{}
	for _, v := range got.DeploymentGroups.Elements() {
		out = append(out, v.(types.Object).Attributes())
	}
	return out
}

func TestUnitDeploymentGroupsDataSource_ListsAndFlattens(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetDeploymentGroups(gomock.Any(), taskagent.GetDeploymentGroupsArgs{Project: converter.String("proj")}).
		Return(&taskagent.GetDeploymentGroupsResponseValue{Value: []taskagent.DeploymentGroup{
			deploymentGroupsTestItem(1, "one"), deploymentGroupsTestItem(2, "two"),
		}}, nil)

	resp, got := deploymentGroupsTestRead(t, mock, deploymentGroupsTestConfig("proj"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proj", got.ID.ValueString())
	items := deploymentGroupsTestObjects(t, got)
	require.Len(t, items, 2)
	assert.Equal(t, types.Int64Value(1), items[0]["id"])
	assert.Equal(t, types.StringValue("one"), items[0]["name"])
	assert.Equal(t, types.StringValue("desc one"), items[0]["description"])
	assert.Equal(t, types.Int64Value(1001), items[0]["pool_id"])
	assert.Equal(t, types.Int64Value(2), items[0]["machine_count"])
	assert.Empty(t, items[0]["machine_tags"].(types.List).Elements(), "no expand: machine_tags is empty")
}

func TestUnitDeploymentGroupsDataSource_PassesEveryFilter(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	filter := taskagent.DeploymentGroupActionFilterValues.Manage
	expand := taskagent.DeploymentGroupExpandsValues.Tags
	mock.EXPECT().GetDeploymentGroups(gomock.Any(), taskagent.GetDeploymentGroupsArgs{
		Project:      converter.String("proj"),
		Name:         converter.String("web"),
		ActionFilter: &filter,
		Expand:       &expand,
		Ids:          &[]int{3, 9},
	}).Return(&taskagent.GetDeploymentGroupsResponseValue{Value: []taskagent.DeploymentGroup{
		deploymentGroupsTestItem(3, "web", "a", "b"),
	}}, nil)

	cfg := deploymentGroupsTestConfig("proj")
	cfg.Name = types.StringValue("web")
	cfg.ActionFilter = types.StringValue("manage")
	cfg.Expand = types.StringValue("tags")
	cfg.Ids = types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(9), types.Int64Value(3)})

	resp, got := deploymentGroupsTestRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	items := deploymentGroupsTestObjects(t, got)
	require.Len(t, items, 1)
	tags := items[0]["machine_tags"].(types.List).Elements()
	require.Len(t, tags, 2)
	assert.Equal(t, types.StringValue("a"), tags[0])
	assert.Equal(t, "web", got.Name.ValueString(), "the filter is kept in state")
}

func TestUnitDeploymentGroupsDataSource_FollowsContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	first := mock.EXPECT().GetDeploymentGroups(gomock.Any(), taskagent.GetDeploymentGroupsArgs{Project: converter.String("proj")}).
		Return(&taskagent.GetDeploymentGroupsResponseValue{
			Value:             []taskagent.DeploymentGroup{deploymentGroupsTestItem(1, "one")},
			ContinuationToken: "next",
		}, nil)
	mock.EXPECT().GetDeploymentGroups(gomock.Any(), taskagent.GetDeploymentGroupsArgs{
		Project: converter.String("proj"), ContinuationToken: converter.String("next"),
	}).After(first).Return(&taskagent.GetDeploymentGroupsResponseValue{
		Value: []taskagent.DeploymentGroup{deploymentGroupsTestItem(2, "two")},
	}, nil)

	resp, got := deploymentGroupsTestRead(t, mock, deploymentGroupsTestConfig("proj"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, got.DeploymentGroups.Elements(), 2)
}

func TestUnitDeploymentGroupsDataSource_RepeatedTokenIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).Times(2).
		Return(&taskagent.GetDeploymentGroupsResponseValue{ContinuationToken: "same"}, nil)

	resp, _ := deploymentGroupsTestRead(t, mock, deploymentGroupsTestConfig("proj"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "twice")
}

func TestUnitDeploymentGroupsDataSource_EmptyList(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).
		Return(&taskagent.GetDeploymentGroupsResponseValue{}, nil)

	resp, got := deploymentGroupsTestRead(t, mock, deploymentGroupsTestConfig("proj"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.DeploymentGroups.IsNull())
	assert.Empty(t, got.DeploymentGroups.Elements())
}

func TestUnitDeploymentGroupsDataSource_APIErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := deploymentGroupsTestRead(t, mock, deploymentGroupsTestConfig("proj"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitDeploymentGroupsDataSource_NilFieldsDoNotPanic(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetDeploymentGroups(gomock.Any(), gomock.Any()).
		Return(&taskagent.GetDeploymentGroupsResponseValue{Value: []taskagent.DeploymentGroup{{Id: converter.Int(5)}}}, nil)

	resp, got := deploymentGroupsTestRead(t, mock, deploymentGroupsTestConfig("proj"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	items := deploymentGroupsTestObjects(t, got)
	require.Len(t, items, 1)
	assert.True(t, items[0]["name"].(types.String).IsNull())
	assert.True(t, items[0]["pool_id"].(types.Int64).IsNull())
	assert.Equal(t, types.Int64Value(0), items[0]["machine_count"])
}

func TestUnitDeploymentGroupsDataSource_ValidatorsRejectBadFilters(t *testing.T) {
	// action_filter and expand accept exactly what the API accepts; "machines" is deprecated and refused.
	cases := map[string]struct {
		accepted []string
		rejected []string
	}{
		"action_filter": {accepted: []string{"none", "manage", "use"}, rejected: []string{"", "all", "Manage"}},
		"expand":        {accepted: []string{"none", "tags"}, rejected: []string{"", "machines", "Tags"}},
	}
	for attrName, tc := range cases {
		for _, v := range tc.accepted {
			assert.False(t, deploymentGroupsValidateString(t, attrName, v), "%s=%q must be accepted", attrName, v)
		}
		for _, v := range tc.rejected {
			assert.True(t, deploymentGroupsValidateString(t, attrName, v), "%s=%q must be rejected", attrName, v)
		}
	}
}

// deploymentGroupsValidateString runs the string validators of the named attribute and reports whether any failed.
func deploymentGroupsValidateString(t *testing.T, attrName, value string) bool {
	t.Helper()
	d := &DeploymentGroupsDataSource{}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	strAttr, ok := schemaResp.Schema.Attributes[attrName].(dsschema.StringAttribute)
	require.True(t, ok, attrName)
	failed := false
	for _, v := range strAttr.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}
