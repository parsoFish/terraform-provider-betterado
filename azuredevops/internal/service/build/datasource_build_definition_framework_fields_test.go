//go:build all || datasource_build_definition_framework

package build

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// bddsDsFieldsRead runs the data source Read with the given lookup configuration against a
// mocked build client set up by expect.
func bddsDsFieldsRead(t *testing.T, config map[string]interface{}, expect func(m *azdosdkmocks.MockBuildClient)) (*datasource.ReadResponse, buildDefinitionDataSourceModel) {
	t.Helper()
	ctx := context.Background()
	m := azdosdkmocks.NewMockBuildClient(gomock.NewController(t))
	expect(m)

	ds := &BuildDefinitionDataSource{client: &client.AggregatedClient{BuildClient: m, Ctx: ctx}}
	schemaResp := &datasource.SchemaResponse{}
	ds.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%s", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range config {
		vals[name] = tftypes.NewValue(objType.AttributeTypes[name], v)
	}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}}, resp)

	var got buildDefinitionDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

func bddsDsFieldsReadByName(t *testing.T, def *build.BuildDefinition) (*datasource.ReadResponse, buildDefinitionDataSourceModel) {
	t.Helper()
	return bddsDsFieldsRead(t, map[string]interface{}{"project_id": "proj-guid", "name": "pipeline"}, func(m *azdosdkmocks.MockBuildClient) {
		m.EXPECT().GetDefinitions(gomock.Any(), gomock.Any()).Return(&build.GetDefinitionsResponseValue{
			Value: []build.BuildDefinitionReference{{Id: def.Id}},
		}, nil)
		m.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(def, nil)
	})
}

// bddsDsFieldsDefinition is a definition with every field the data source reports set to a
// non-default value.
func bddsDsFieldsDefinition(t *testing.T) *build.BuildDefinition {
	t.Helper()
	def := apiDefinition()
	def.Description = converter.String("nightly build")
	def.Comment = converter.String("tuned the timeouts")
	def.BuildNumberFormat = converter.String("$(Date:yyyyMMdd)$(Rev:.r)")
	def.BadgeEnabled = converter.Bool(true)
	def.JobTimeoutInMinutes = converter.Int(45)
	def.JobCancelTimeoutInMinutes = converter.Int(10)
	def.DropLocation = converter.String(`\\share\drop`)
	def.Demands = &[]interface{}{"npm", "Agent.Version -gtVersion 2.0.0"}
	def.DraftOf = &build.DefinitionReference{Id: converter.Int(5), Name: converter.String("base")}
	def.Drafts = &[]build.DefinitionReference{{Id: converter.Int(6), Name: converter.String("draft-a")}}
	def.CreatedDate = &azuredevops.Time{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	return def
}

// build-106: a lookup by definition ID reads the definition directly and reports its name.
func TestDataSourceRead_ByDefinitionID(t *testing.T) {
	def := apiDefinition()
	resp, got := bddsDsFieldsRead(t, map[string]interface{}{"project_id": "proj-guid", "definition_id": int64(11)}, func(m *azdosdkmocks.MockBuildClient) {
		m.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args build.GetDefinitionArgs) (*build.BuildDefinition, error) {
			assert.Equal(t, 11, *args.DefinitionId)
			assert.Equal(t, "proj-guid", *args.Project)
			return def, nil
		})
	})
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.Equal(t, "11", got.ID.ValueString())
	assert.Equal(t, int64(11), got.DefinitionID.ValueInt64())
	assert.Equal(t, "pipeline", got.Name.ValueString(), "the name is read from the definition")
	assert.Equal(t, `\`, got.Path.ValueString())
}

func TestDataSourceRead_ByNameReportsTheDefinitionID(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.Equal(t, int64(11), got.DefinitionID.ValueInt64())
}

func TestDataSourceRead_DefinitionIDNotFoundAndOtherErrorsAreDistinct(t *testing.T) {
	cfg := map[string]interface{}{"project_id": "proj-guid", "definition_id": int64(404)}
	resp, _ := bddsDsFieldsRead(t, cfg, func(m *azdosdkmocks.MockBuildClient) {
		m.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(nil, wrapped(404, "DefinitionNotFoundException"))
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Not found", resp.Diagnostics.Errors()[0].Summary())

	resp, _ = bddsDsFieldsRead(t, cfg, func(m *azdosdkmocks.MockBuildClient) {
		m.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(nil, wrapped(500, "Boom"))
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Read error", resp.Diagnostics.Errors()[0].Summary(), "a 500 is never read as gone")
}

func TestDataSourceSchema_NameOrDefinitionIDIsExactlyOne(t *testing.T) {
	ctx := context.Background()
	d := &BuildDefinitionDataSource{}
	schemaResp := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	nameAttr, ok := schemaResp.Schema.Attributes["name"].(schema.StringAttribute)
	require.True(t, ok)
	require.NotEmpty(t, nameAttr.Validators)

	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	validate := func(name, id interface{}) bool {
		vals := map[string]tftypes.Value{}
		for n, typ := range objType.AttributeTypes {
			vals[n] = tftypes.NewValue(typ, nil)
		}
		vals["name"] = tftypes.NewValue(tftypes.String, name)
		vals["definition_id"] = tftypes.NewValue(tftypes.Number, id)
		cfg := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}
		nameVal := types.StringNull()
		if name != nil {
			nameVal = types.StringValue(name.(string))
		}
		req := validator.StringRequest{Path: path.Root("name"), PathExpression: path.MatchRoot("name"), Config: cfg, ConfigValue: nameVal}
		failed := false
		for _, v := range nameAttr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(ctx, req, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return !failed
	}
	assert.True(t, validate("pipeline", nil), "name alone is accepted")
	assert.True(t, validate(nil, int64(7)), "definition_id alone is accepted")
	assert.False(t, validate("pipeline", int64(7)), "both are rejected")
	assert.False(t, validate(nil, nil), "neither is rejected")
}

// build-109..116, 147, 148, 152, 153, 155, 156: the scalar and reference attributes.
func TestDataSourceRead_ReportsTheDefinitionFields(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, bddsDsFieldsDefinition(t))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	assert.Equal(t, "nightly build", got.Description.ValueString())
	assert.Equal(t, "tuned the timeouts", got.Comment.ValueString())
	assert.Equal(t, "$(Date:yyyyMMdd)$(Rev:.r)", got.BuildNumberFormat.ValueString())
	assert.True(t, got.BadgeEnabled.ValueBool())
	assert.Equal(t, int64(45), got.JobTimeoutMins.ValueInt64())
	assert.Equal(t, int64(10), got.JobCancelTimeoutMins.ValueInt64())
	assert.Equal(t, `\\share\drop`, got.DropLocation.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05Z", got.CreatedDate.ValueString())
	assert.Equal(t, int64(9), got.AgentPoolID.ValueInt64())
	assert.True(t, got.AgentPoolIsHosted.ValueBool())

	var demands []string
	require.False(t, got.Demands.ElementsAs(context.Background(), &demands, false).HasError())
	assert.Equal(t, []string{"npm", "Agent.Version -gtVersion 2.0.0"}, demands)

	assert.Equal(t, "id-1", got.AuthoredBy.Attributes()["id"].(types.String).ValueString())
	assert.Equal(t, "Dev", got.AuthoredBy.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "dev@example.invalid", got.AuthoredBy.Attributes()["unique_name"].(types.String).ValueString())
	assert.Equal(t, int64(5), got.DraftOf.Attributes()["id"].(types.Int64).ValueInt64())
	assert.Equal(t, "base", got.DraftOf.Attributes()["name"].(types.String).ValueString())
	require.Len(t, got.Drafts.Elements(), 1)
	assert.Equal(t, "draft-a", got.Drafts.Elements()[0].(types.Object).Attributes()["name"].(types.String).ValueString())
}

func TestDataSourceRead_UnsetFieldsAreNullAndNotDraftHasNone(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	for name, v := range map[string]interface{ IsNull() bool }{
		"description": got.Description, "comment": got.Comment, "build_number_format": got.BuildNumberFormat,
		"drop_location": got.DropLocation, "demands": got.Demands, "draft_of": got.DraftOf,
		"job_timeout_in_minutes": got.JobTimeoutMins, "job_cancel_timeout_in_minutes": got.JobCancelTimeoutMins,
	} {
		assert.True(t, v.IsNull(), name)
	}
	assert.False(t, got.BadgeEnabled.ValueBool())
	assert.False(t, got.Drafts.IsNull())
	assert.Empty(t, got.Drafts.Elements())
}

// build-104: the schedule trigger's entries.
func TestDataSourceRead_ReportsSchedules(t *testing.T) {
	def := apiDefinition()
	def.Triggers = &[]interface{}{bddsDsJSON(t, `{"triggerType":"schedule","schedules":[
	  {"branchFilters":["+refs/heads/main","-refs/heads/old"],"daysToBuild":5,"scheduleOnlyWithChanges":false,
	   "startHours":5,"startMinutes":30,"timeZoneId":"Pacific Standard Time","scheduleJobId":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"},
	  {"branchFilters":["+refs/heads/dev"],"daysToBuild":"saturday, sunday","scheduleOnlyWithChanges":true,
	   "startHours":23,"startMinutes":45,"timeZoneId":"UTC","scheduleJobId":"11111111-2222-3333-4444-555555555555"}]}`)}
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var scheds []buildDefinitionScheduleModel
	require.False(t, got.Schedules.ElementsAs(context.Background(), &scheds, false).HasError())
	require.Len(t, scheds, 2)

	var days []string
	require.False(t, scheds[0].DaysToBuild.ElementsAs(context.Background(), &days, false).HasError())
	assert.ElementsMatch(t, []string{"Mon", "Wed"}, days)
	assert.False(t, scheds[0].ScheduleOnlyWithChanges.ValueBool())
	assert.Equal(t, int64(5), scheds[0].StartHours.ValueInt64())
	assert.Equal(t, int64(30), scheds[0].StartMinutes.ValueInt64())
	assert.Equal(t, "Pacific Standard Time", scheds[0].TimeZoneID.ValueString())
	assert.Equal(t, "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", scheds[0].ScheduleJobID.ValueString())
	assert.True(t, scheds[0].BranchFilter.Equal(filterList(t, []string{"refs/heads/main"}, []string{"refs/heads/old"})))

	require.False(t, scheds[1].DaysToBuild.ElementsAs(context.Background(), &days, false).HasError())
	assert.ElementsMatch(t, []string{"Sat", "Sun"}, days)
	assert.True(t, scheds[1].ScheduleOnlyWithChanges.ValueBool())
	assert.Equal(t, int64(23), scheds[1].StartHours.ValueInt64())
}

func TestDataSourceRead_NoScheduleTriggerIsAnEmptyList(t *testing.T) {
	resp, got := bddsDsFieldsReadByName(t, apiDefinition())
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.False(t, got.Schedules.IsNull())
	assert.Empty(t, got.Schedules.Elements())
	assert.False(t, got.BuildCompletionTrigger.IsNull())
	assert.Empty(t, got.BuildCompletionTrigger.Elements())
}

// build-139..141: the build completion trigger.
func TestDataSourceRead_ReportsTheBuildCompletionTrigger(t *testing.T) {
	def := apiDefinition()
	def.Triggers = &[]interface{}{bddsDsJSON(t, `{"triggerType":"buildCompletion","requiresSuccessfulBuild":false,
	  "branchFilters":["+refs/heads/main"],"definition":{"id":42,"project":{"id":"proj-guid"}}}`)}
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var trig []buildDefinitionCompletionTriggerModel
	require.False(t, got.BuildCompletionTrigger.ElementsAs(context.Background(), &trig, false).HasError())
	require.Len(t, trig, 1)
	assert.Equal(t, int64(42), trig[0].DefinitionID.ValueInt64())
	assert.False(t, trig[0].RequiresSuccessfulBuild.ValueBool())
	assert.True(t, trig[0].BranchFilter.Equal(filterList(t, []string{"refs/heads/main"}, nil)))
}

// build-166..173: the designer jobs' own settings and their dependencies.
func TestDataSourceRead_ReportsTheJobSettings(t *testing.T) {
	def := apiDefinition()
	def.Process = bddsDsJSON(t, `{"type":1,"phases":[
	  {"name":"build","refName":"build","condition":"succeeded()","jobTimeoutInMinutes":30,"jobCancelTimeoutInMinutes":5,
	   "jobAuthorizationScope":"project","target":{"type":1,"executionOptions":{"type":0}},"steps":[]},
	  {"name":"deploy","refName":"deploy","condition":"always()","jobTimeoutInMinutes":0,"jobCancelTimeoutInMinutes":1,
	   "jobAuthorizationScope":"projectCollection","dependencies":[{"scope":"build","event":"Completed"},{"scope":"lint","event":"Succeeded"}],
	   "target":{"type":2,"executionOptions":{"type":0}},"steps":[]}]}`)
	resp, got := bddsDsFieldsReadByName(t, def)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	jobs := got.Jobs.Elements()
	require.Len(t, jobs, 2)
	first := jobs[0].(types.Object).Attributes()
	assert.Equal(t, "build", first["name"].(types.String).ValueString())
	assert.Equal(t, "build", first["ref_name"].(types.String).ValueString())
	assert.Equal(t, "succeeded()", first["condition"].(types.String).ValueString())
	assert.Equal(t, int64(30), first["job_timeout_in_minutes"].(types.Int64).ValueInt64())
	assert.Equal(t, int64(5), first["job_cancel_timeout_in_minutes"].(types.Int64).ValueInt64())
	assert.Equal(t, "project", first["job_authorization_scope"].(types.String).ValueString())
	assert.Empty(t, first["dependencies"].(types.List).Elements())

	second := jobs[1].(types.Object).Attributes()
	assert.Equal(t, "always()", second["condition"].(types.String).ValueString())
	assert.Equal(t, int64(0), second["job_timeout_in_minutes"].(types.Int64).ValueInt64())
	deps := second["dependencies"].(types.List).Elements()
	require.Len(t, deps, 2)
	assert.Equal(t, "build", deps[0].(types.Object).Attributes()["scope"].(types.String).ValueString())
	assert.Equal(t, "Completed", deps[0].(types.Object).Attributes()["event"].(types.String).ValueString())
	assert.Equal(t, "lint", deps[1].(types.Object).Attributes()["scope"].(types.String).ValueString())
	assert.Equal(t, "Succeeded", deps[1].(types.Object).Attributes()["event"].(types.String).ValueString())
}

func TestDataSourceFlattenJobs_NonObjectDependencyIsAnError(t *testing.T) {
	_, err := bddsDsFlattenJobs(context.Background(), map[string]interface{}{"phases": []interface{}{
		map[string]interface{}{"name": "a", "dependencies": []interface{}{"oops"}},
	}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dependency 0")
}

// build-086 / build-158: the process-level agent specification of a designer pipeline is the
// agent_specification attribute, written and read at process.target.agentSpecification.
func TestDesignerProcess_AgentSpecificationRoundTripsAtTheProcessTarget(t *testing.T) {
	process := expandBdFwProcess("", types.StringValue("windows-2022"), []interface{}{map[string]interface{}{"name": "p"}})
	pm, ok := process.(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, designerProcessType, pm["type"])
	spec := pm["target"].(map[string]interface{})["agentSpecification"].(map[string]interface{})
	assert.Equal(t, "windows-2022", spec["identifier"])

	// The service returns the same shape; both the resource and the data source read it.
	assert.Equal(t, "windows-2022", bdFwAgentSpecFromProcess(bddsDsJSON(t, `{"type":1,"phases":[],"target":{"agentSpecification":{"identifier":"windows-2022"}}}`), types.StringNull()).ValueString())
}
