//go:build all || resource_task_group_framework

package taskagent

import (
	"context"
	"testing"

	"github.com/google/uuid"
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

// taskGroupUnknownExtras marks the read-only attributes added after the first
// parity model unknown, as the framework hands them over in a plan.
func taskGroupUnknownExtras(m *taskGroupModel) {
	unknownStr := types.StringUnknown()
	unknownBool := types.BoolUnknown()
	m.OutputVariables, m.Owner, m.PackageLocation, m.PackageType = unknownStr, unknownStr, unknownStr, unknownStr
	m.ParentDefinitionID, m.PostJobExecution, m.PreJobExecution = unknownStr, unknownStr, unknownStr
	m.ReleaseNotes, m.Restrictions, m.SourceDefinitions, m.SourceLocation = unknownStr, unknownStr, unknownStr, unknownStr
	m.Preview, m.ServerOwned, m.ShowEnvironmentVars = unknownBool, unknownBool, unknownBool
	m.Satisfies = types.ListUnknown(types.StringType)
	m.Visibility = types.ListUnknown(types.StringType)
}

func taskGroupExtrasPopulatedAPI() *taskagent.TaskGroup {
	parent := uuid.New()
	tg := taskGroupParityAPI(uuid.New(), "x1", 4)
	tg.OutputVariables = &[]taskagent.TaskOutputVariable{{Name: converter.String("out"), Description: converter.String("an output")}}
	tg.Owner = converter.String("team")
	tg.PackageLocation = converter.String("/pkg")
	tg.PackageType = converter.String("zip")
	tg.ParentDefinitionId = &parent
	tg.PostJobExecution = &map[string]interface{}{"Node": map[string]interface{}{"target": "post.js"}}
	tg.PreJobExecution = &map[string]interface{}{"Node": map[string]interface{}{"target": "pre.js"}}
	tg.Preview = converter.Bool(true)
	tg.ReleaseNotes = converter.String("fixed a thing")
	taskCommandMode := taskagent.TaskCommandMode("restricted")
	tg.Restrictions = &taskagent.TaskRestrictions{Commands: &taskagent.TaskCommandRestrictions{Mode: &taskCommandMode}}
	tg.Satisfies = &[]string{"Cmd", "Node"}
	tg.ServerOwned = converter.Bool(true)
	tg.ShowEnvironmentVariables = converter.Bool(true)
	tg.SourceDefinitions = &[]taskagent.TaskSourceDefinition{{Endpoint: converter.String("/e")}}
	tg.SourceLocation = converter.String("/src")
	tg.Visibility = &[]string{"Build", "Release"}
	return tg
}

func TestUnitTaskGroup_ReadOnlyExtras_FromAPI(t *testing.T) {
	tg := taskGroupExtrasPopulatedAPI()
	got, diags := taskGroupExtrasFrom(tg)
	require.False(t, diags.HasError(), "%v", diags)

	assert.JSONEq(t, `[{"name":"out","description":"an output"}]`, got.OutputVariables.ValueString())
	assert.Equal(t, "team", got.Owner.ValueString())
	assert.Equal(t, "/pkg", got.PackageLocation.ValueString())
	assert.Equal(t, "zip", got.PackageType.ValueString())
	assert.Equal(t, tg.ParentDefinitionId.String(), got.ParentDefinitionID.ValueString())
	assert.JSONEq(t, `{"Node":{"target":"post.js"}}`, got.PostJobExecution.ValueString())
	assert.JSONEq(t, `{"Node":{"target":"pre.js"}}`, got.PreJobExecution.ValueString())
	assert.True(t, got.Preview.ValueBool())
	assert.Equal(t, "fixed a thing", got.ReleaseNotes.ValueString())
	assert.JSONEq(t, `{"commands":{"mode":"restricted"}}`, got.Restrictions.ValueString())
	assert.True(t, got.ServerOwned.ValueBool())
	assert.True(t, got.ShowEnvironmentVars.ValueBool())
	assert.JSONEq(t, `[{"endpoint":"/e"}]`, got.SourceDefinitions.ValueString())
	assert.Equal(t, "/src", got.SourceLocation.ValueString())

	var satisfies, visibility []string
	require.False(t, got.Satisfies.ElementsAs(context.Background(), &satisfies, false).HasError())
	require.False(t, got.Visibility.ElementsAs(context.Background(), &visibility, false).HasError())
	assert.Equal(t, []string{"Cmd", "Node"}, satisfies)
	assert.Equal(t, []string{"Build", "Release"}, visibility)
}

func TestUnitTaskGroup_ReadOnlyExtras_AbsentAreEmptyNotNull(t *testing.T) {
	got, diags := taskGroupExtrasFrom(&taskagent.TaskGroup{})
	require.False(t, diags.HasError())
	for name, v := range map[string]types.String{
		"output_variables": got.OutputVariables, "owner": got.Owner, "package_location": got.PackageLocation,
		"package_type": got.PackageType, "parent_definition_id": got.ParentDefinitionID,
		"post_job_execution": got.PostJobExecution, "pre_job_execution": got.PreJobExecution,
		"release_notes": got.ReleaseNotes, "restrictions": got.Restrictions,
		"source_definitions": got.SourceDefinitions, "source_location": got.SourceLocation,
	} {
		assert.False(t, v.IsNull() || v.IsUnknown(), name)
		assert.Equal(t, "", v.ValueString(), name)
	}
	for name, v := range map[string]types.Bool{"preview": got.Preview, "server_owned": got.ServerOwned, "show_environment_variables": got.ShowEnvironmentVars} {
		assert.False(t, v.IsNull() || v.IsUnknown() || v.ValueBool(), name)
	}
	for name, v := range map[string]types.List{"satisfies": got.Satisfies, "visibility": got.Visibility} {
		assert.False(t, v.IsNull() || v.IsUnknown(), name)
		assert.Empty(t, v.Elements(), name)
	}
}

func TestUnitTaskGroup_Create_StateCarriesTheReadOnlyExtras(t *testing.T) {
	h := newTaskGroupParityHarness(t)
	api := taskGroupExtrasPopulatedAPI()
	h.mock.EXPECT().AddTaskGroup(gomock.Any(), gomock.Any()).Return(api, nil)

	resp, got := h.create(t, taskGroupParityModel(t, "x1"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "team", got.Owner.ValueString())
	assert.Equal(t, "zip", got.PackageType.ValueString())
	assert.Equal(t, "fixed a thing", got.ReleaseNotes.ValueString())
	assert.True(t, got.ServerOwned.ValueBool())
	assert.Len(t, got.Visibility.Elements(), 2)
	assert.False(t, got.Owner.IsUnknown() || got.Satisfies.IsUnknown(), "no extra stays unknown after a create")
}

func TestUnitTaskGroupDataSource_Read_ExposesTheNewReadOnlyExtras(t *testing.T) {
	ctx := context.Background()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	tg := taskGroupExtrasPopulatedAPI()
	mock.EXPECT().GetTaskGroups(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskGroup{*tg}, nil)

	d := &TaskGroupDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: ctx}}
	sch := datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	cfg := tfsdk.Config{Schema: sch.Schema, Raw: dataSourceConfigRaw(t, sch, tg.Id.String())}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema}}
	d.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got taskGroupDataModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "team", got.Owner.ValueString())
	assert.Equal(t, tg.ParentDefinitionId.String(), got.ParentDefinitionID.ValueString())
	assert.True(t, got.Preview.ValueBool())
	assert.JSONEq(t, `{"Node":{"target":"pre.js"}}`, got.PreJobExecution.ValueString())
	assert.Len(t, got.Satisfies.Elements(), 2)
}
