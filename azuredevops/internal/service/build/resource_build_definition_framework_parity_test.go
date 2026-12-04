//go:build all || resource_build_definition_framework

package build

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const testOptionID = "5d58cc01-7c75-450c-be18-a388ddb129ec"

func repoModelOf(t *testing.T, m buildDefinitionModel) buildDefinitionRepositoryModel {
	t.Helper()
	var repos []buildDefinitionRepositoryModel
	require.False(t, m.Repository.ElementsAs(context.Background(), &repos, false).HasError())
	require.Len(t, repos, 1)
	return repos[0]
}

func withRepo(t *testing.T, m buildDefinitionModel, edit func(r *buildDefinitionRepositoryModel)) buildDefinitionModel {
	t.Helper()
	r := repoModelOf(t, m)
	edit(&r)
	m.Repository = objList(t, bdFwRepoObjType, r)
	return m
}

// ── schema ───────────────────────────────────────────────────────────────────

func TestParitySchema_DeclaresTheNewSurface(t *testing.T) {
	t.Parallel()
	s := bdSchema(t).Schema
	for _, a := range []string{"quality", "queue_id", "latest_completed_build", "process_resources"} {
		require.Contains(t, s.Attributes, a)
		assert.True(t, s.Attributes[a].IsComputed(), "%s must be computed", a)
		assert.False(t, s.Attributes[a].IsOptional(), "%s must not be settable", a)
	}
	for _, a := range []string{"process_type", "properties"} {
		require.Contains(t, s.Attributes, a)
		assert.True(t, s.Attributes[a].IsOptional() && s.Attributes[a].IsComputed(), "%s must be optional and computed", a)
	}
	for _, b := range []string{"option", "retention_rule", "process_parameters"} {
		assert.Contains(t, s.Blocks, b)
	}
}

// ── computed attributes (build-050, -053, -092, -087..-090, -099) ────────────

func TestFlatten_QualityQueueProcessTypeAndLatestCompletedBuild(t *testing.T) {
	t.Parallel()
	def := apiDefinition()
	quality := build.DefinitionQualityValues.Draft
	def.Quality = &quality
	def.Queue.Id = converter.Int(1917)
	status, result := build.BuildStatusValues.Completed, build.BuildResultValues.Failed
	def.LatestCompletedBuild = &build.Build{Id: converter.Int(129), BuildNumber: converter.String("1.1"), Status: &status, Result: &result}

	m := newTestModel(t)
	require.NoError(t, flattenBdFwDefinition(context.Background(), def, "proj-guid", &m))
	assert.Equal(t, "draft", m.Quality.ValueString())
	assert.Equal(t, int64(1917), m.QueueID.ValueInt64(), "queue_id is the queue's own id, not the pool's")
	assert.Equal(t, int64(9), m.AgentPoolID.ValueInt64())
	assert.Equal(t, int64(yamlProcessType), m.ProcessType.ValueInt64())
}

func TestRead_ReportsTheLatestCompletedBuild(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema
	state := classicPlan(t)
	state.ID = types.StringValue("11")
	state.LatestBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	state.LatestCompletedBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)

	status, result := build.BuildStatusValues.Completed, build.BuildResultValues.Succeeded
	def := classicDefinition("pipeline", 1)
	def.LatestCompletedBuild = &build.Build{Id: converter.Int(128), Status: &status, Result: &result}
	m.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.GetDefinitionArgs) (*build.BuildDefinition, error) {
			require.NotNil(t, a.PropertyFilters)
			assert.Equal(t, []string{"*"}, *a.PropertyFilters, "the property bag is only returned when asked for")
			return def, nil
		})
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: bdRaw(t, state)}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: bdRaw(t, state)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got buildDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(128), got.LatestCompletedBuild.Attributes()["id"].(types.Int64).ValueInt64())
	assert.Equal(t, "succeeded", got.LatestCompletedBuild.Attributes()["result"].(types.String).ValueString())
	assert.True(t, got.LatestBuild.IsNull(), "no running build: latest_build stays null while latest_completed_build is set")
}

func TestFlattenProcessResources(t *testing.T) {
	t.Parallel()
	endpoint := uuid.New()
	file := uuid.New()
	process := map[string]interface{}{"type": float64(2), "resources": map[string]interface{}{
		"endpoints":      []interface{}{map[string]interface{}{"id": endpoint.String(), "alias": "svc"}},
		"files":          []interface{}{map[string]interface{}{"id": file.String()}},
		"queues":         []interface{}{map[string]interface{}{"id": float64(7), "alias": "pool"}},
		"variableGroups": []interface{}{map[string]interface{}{"id": float64(3), "alias": "vg"}},
	}}
	obj, err := flattenBdFwProcessResources(process)
	require.NoError(t, err)
	attrs := obj.Attributes()
	endpoints := attrs["endpoints"].(types.List).Elements()
	require.Len(t, endpoints, 1)
	assert.Equal(t, endpoint.String(), endpoints[0].(types.Object).Attributes()["id"].(types.String).ValueString())
	assert.Equal(t, "svc", endpoints[0].(types.Object).Attributes()["alias"].(types.String).ValueString())
	files := attrs["files"].(types.List).Elements()
	require.Len(t, files, 1)
	assert.True(t, files[0].(types.Object).Attributes()["alias"].(types.String).IsNull())
	queues := attrs["queues"].(types.List).Elements()
	assert.Equal(t, int64(7), queues[0].(types.Object).Attributes()["id"].(types.Int64).ValueInt64())
	groups := attrs["variable_groups"].(types.List).Elements()
	assert.Equal(t, "vg", groups[0].(types.Object).Attributes()["alias"].(types.String).ValueString())

	typed, err := flattenBdFwProcessResources(&build.YamlProcess{Resources: &build.BuildProcessResources{
		VariableGroups: &[]build.VariableGroupReference{{Id: converter.Int(9)}},
	}})
	require.NoError(t, err)
	assert.Len(t, typed.Attributes()["variable_groups"].(types.List).Elements(), 1)
}

func TestFlattenProcessResources_NoneIsEmptyListsNeverNull(t *testing.T) {
	t.Parallel()
	for _, process := range []interface{}{nil, map[string]interface{}{"type": float64(2)}, map[string]interface{}{"resources": nil}} {
		obj, err := flattenBdFwProcessResources(process)
		require.NoError(t, err)
		require.False(t, obj.IsNull())
		for name, v := range obj.Attributes() {
			assert.False(t, v.IsNull(), name)
			assert.Empty(t, v.(types.List).Elements(), name)
		}
	}
}

func TestFlattenProcessType(t *testing.T) {
	t.Parallel()
	assert.Equal(t, int64(1), flattenBdFwProcessType(map[string]interface{}{"type": float64(1)}, true, types.Int64Unknown()).ValueInt64())
	assert.Equal(t, int64(2), flattenBdFwProcessType(&build.YamlProcess{Type: converter.Int(2)}, false, types.Int64Unknown()).ValueInt64())
	// A response that carries no type: the prior value, else the shape.
	assert.Equal(t, int64(2), flattenBdFwProcessType(nil, false, types.Int64Unknown()).ValueInt64())
	assert.Equal(t, int64(1), flattenBdFwProcessType(nil, true, types.Int64Unknown()).ValueInt64())
	assert.Equal(t, int64(1), flattenBdFwProcessType(nil, false, types.Int64Value(1)).ValueInt64())
}

func TestValidateProcessType(t *testing.T) {
	t.Parallel()
	jobs := objList(t, bdFwJobObjType, completeJob(buildDefinitionJobModel{}))
	noJobs := types.ListValueMust(bdFwJobObjType, []attr.Value{})

	assert.False(t, bdFwValidateProcessType(types.Int64Value(1), jobs).HasError())
	assert.False(t, bdFwValidateProcessType(types.Int64Value(2), noJobs).HasError())
	assert.False(t, bdFwValidateProcessType(types.Int64Null(), jobs).HasError(), "unset follows the jobs")
	assert.False(t, bdFwValidateProcessType(types.Int64Value(1), types.ListUnknown(bdFwJobObjType)).HasError(), "an unknown jobs list is decided at apply")
	assert.True(t, bdFwValidateProcessType(types.Int64Value(1), noJobs).HasError(), "a designer process needs jobs")
	assert.True(t, bdFwValidateProcessType(types.Int64Value(2), jobs).HasError(), "a YAML process has no jobs")
}

// ── repository (build-042..045) ──────────────────────────────────────────────

func TestExpandRepository_CheckoutOptions(t *testing.T) {
	t.Parallel()
	m := withRepo(t, newTestModel(t), func(r *buildDefinitionRepositoryModel) {
		r.CheckoutSubmodules = types.BoolValue(true)
		r.Clean = types.StringValue("false")
		r.RootFolder = types.StringValue("$/Proj")
		r.Properties = strMap(t, map[string]string{"fetchDepth": "3", "gitLfsSupport": "true"})
	})
	def, err := (&BuildDefinitionResource{}).expandBuildDefinitionFw(context.Background(), m, "")
	require.NoError(t, err)
	repo := def.Repository
	assert.True(t, *repo.CheckoutSubmodules)
	assert.Equal(t, "false", *repo.Clean, "clean is a string and false is a value, not unset")
	assert.Equal(t, "$/Proj", *repo.RootFolder)
	assert.Equal(t, map[string]string{
		"fetchDepth": "3", "gitLfsSupport": "true", "connectedServiceId": "", "reportBuildStatus": "true",
	}, *repo.Properties)
}

func TestExpandRepository_UnsetCheckoutOptionsAreOmitted(t *testing.T) {
	t.Parallel()
	def, err := (&BuildDefinitionResource{}).expandBuildDefinitionFw(context.Background(), newTestModel(t), "")
	require.NoError(t, err)
	assert.Nil(t, def.Repository.CheckoutSubmodules, "an unknown value is left to the service")
	assert.Nil(t, def.Repository.Clean)
	assert.Nil(t, def.Repository.RootFolder)
	assert.Equal(t, map[string]string{"connectedServiceId": "", "reportBuildStatus": "true"}, *def.Repository.Properties)
}

func TestFlattenRepository_CheckoutOptionsAndProperties(t *testing.T) {
	t.Parallel()
	def := apiDefinition()
	def.Repository.Clean = converter.String("true")
	def.Repository.CheckoutSubmodules = converter.Bool(true)
	def.Repository.RootFolder = converter.String("$/zz")
	def.Repository.Properties = &map[string]string{
		"connectedServiceId": "", "reportBuildStatus": "true", "fetchDepth": "3", "gitLfsSupport": "true",
	}

	m := newTestModel(t)
	require.NoError(t, flattenBdFwDefinition(context.Background(), def, "proj-guid", &m))
	r := repoModelOf(t, m)
	assert.True(t, r.CheckoutSubmodules.ValueBool())
	assert.Equal(t, "true", r.Clean.ValueString())
	assert.Equal(t, "$/zz", r.RootFolder.ValueString())
	props, err := bdFwStringsFromMap(context.Background(), r.Properties)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"fetchDepth": "3", "gitLfsSupport": "true"}, props,
		"the attributes with their own entry are not repeated in the property map")

	// With a configured set of keys only those are tracked: a key the service adds on its own
	// (GitHub does) can never contradict the plan.
	configured := withRepo(t, newTestModel(t), func(r *buildDefinitionRepositoryModel) {
		r.Properties = strMap(t, map[string]string{"fetchDepth": "1"})
	})
	require.NoError(t, flattenBdFwDefinition(context.Background(), def, "proj-guid", &configured))
	props, err = bdFwStringsFromMap(context.Background(), repoModelOf(t, configured).Properties)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"fetchDepth": "3"}, props, "the value is read back, the unconfigured key is not shown")
}

func TestFlattenRepository_NothingSetIsNullAndFalse(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	require.NoError(t, flattenBdFwDefinition(context.Background(), apiDefinition(), "proj-guid", &m))
	r := repoModelOf(t, m)
	assert.False(t, r.CheckoutSubmodules.ValueBool())
	assert.True(t, r.Clean.IsNull())
	assert.True(t, r.RootFolder.IsNull())
	assert.True(t, r.Properties.IsNull(), "no extra property is null, never unknown")
}

func TestRepositoryProperties_RejectManagedKeys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	block, ok := bdSchema(t).Schema.Blocks["repository"].(rschema.ListNestedBlock)
	require.True(t, ok)
	attribute, ok := block.NestedObject.Attributes["properties"].(rschema.MapAttribute)
	require.True(t, ok)
	validate := func(kv map[string]string) bool {
		resp := &validator.MapResponse{}
		for _, v := range attribute.Validators {
			v.ValidateMap(ctx, validator.MapRequest{Path: path.Root("properties"), ConfigValue: strMap(t, kv)}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, validate(map[string]string{"fetchDepth": "3"}))
	assert.True(t, validate(map[string]string{"reportBuildStatus": "false"}), "report_build_status has its own attribute")
	assert.True(t, validate(map[string]string{"connectedServiceId": "x"}), "service_connection_id has its own attribute")
}

// ── pull request trigger (build-035, -036) ───────────────────────────────────

func TestExpandPRTrigger_CommentRequiredNonContributors(t *testing.T) {
	t.Parallel()
	trig, err := expandBdFwPRTrigger(context.Background(), prModel(t, true, "main", "NonTeamMembersAndNonContributors"))
	require.NoError(t, err)
	assert.Equal(t, true, trig["isCommentRequiredForPullRequest"])
	assert.Equal(t, true, trig["requireCommentsForNonTeamMemberAndNonContributors"])
	assert.Equal(t, false, trig["requireCommentsForNonTeamMembersOnly"])

	for _, other := range []string{"", "All", "NonTeamMembers"} {
		trig, err := expandBdFwPRTrigger(context.Background(), prModel(t, true, "main", other))
		require.NoError(t, err)
		assert.Equal(t, false, trig["requireCommentsForNonTeamMemberAndNonContributors"], other)
	}
}

func TestFlattenPRTrigger_CommentRequiredRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, value := range bdFwCommentRequiredValues {
		trig, err := expandBdFwPRTrigger(ctx, prModel(t, true, "main", value))
		require.NoError(t, err)
		back, err := bdFwFlattenPRTrigger(ctx, trig, true, nil)
		require.NoError(t, err)
		assert.Equal(t, value, back.CommentRequired.ValueString())
	}
}

func TestCommentRequiredValidatorAcceptsTheNewValue(t *testing.T) {
	t.Parallel()
	assert.Contains(t, bdFwCommentRequiredValues, "NonTeamMembersAndNonContributors")
	assert.Len(t, bdFwCommentRequiredValues, 4)
}

func TestPRTrigger_ForksAllowFullAccessToken(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := prModel(t, true, "main", "")
	var prs []buildDefinitionPRTriggerModel
	require.False(t, m.ElementsAs(ctx, &prs, false).HasError())
	forks := objList(t, bdFwForksObjType, buildDefinitionForksModel{
		Enabled: types.BoolValue(true), ShareSecrets: types.BoolValue(false), AllowFullAccessToken: types.BoolValue(true),
	})
	prs[0].Forks = forks
	trig, err := expandBdFwPRTrigger(ctx, objList(t, bdFwPRObjType, prs[0]))
	require.NoError(t, err)
	assert.Equal(t, true, trig["forks"].(map[string]interface{})["allowFullAccessToken"])

	back, err := bdFwFlattenPRTrigger(ctx, trig, true, nil)
	require.NoError(t, err)
	var got []buildDefinitionForksModel
	require.False(t, back.Forks.ElementsAs(ctx, &got, false).HasError())
	assert.True(t, got[0].AllowFullAccessToken.ValueBool())
	assert.True(t, got[0].Enabled.ValueBool())
}

// ── option and properties (build-018..020, -010) ─────────────────────────────

func optionList(t *testing.T, opts ...buildDefinitionOptionModel) types.List {
	t.Helper()
	return objList(t, bdFwOptionObjType, opts...)
}

func TestExpandOptions(t *testing.T) {
	t.Parallel()
	list := optionList(
		t,
		buildDefinitionOptionModel{DefinitionID: types.StringValue(testOptionID), Enabled: types.BoolValue(true), Inputs: strMap(t, map[string]string{"branchFilters": `["+refs/heads/main"]`})},
		buildDefinitionOptionModel{DefinitionID: types.StringValue(uuid.NewString()), Enabled: types.BoolValue(false), Inputs: types.MapUnknown(types.StringType)},
	)
	got, err := expandBdFwOptions(context.Background(), list)
	require.NoError(t, err)
	require.Len(t, *got, 2)
	assert.Equal(t, testOptionID, (*got)[0].Definition.Id.String())
	assert.True(t, *(*got)[0].Enabled)
	assert.Equal(t, map[string]string{"branchFilters": `["+refs/heads/main"]`}, *(*got)[0].Inputs)
	assert.False(t, *(*got)[1].Enabled)
	assert.Nil(t, (*got)[1].Inputs, "unset inputs are left to the service's defaults")

	none, err := expandBdFwOptions(context.Background(), types.ListValueMust(bdFwOptionObjType, []attr.Value{}))
	require.NoError(t, err)
	require.NotNil(t, none)
	assert.Empty(t, *none, "an empty list is sent, so removing the blocks removes the options")

	unknown, err := expandBdFwOptions(context.Background(), types.ListUnknown(bdFwOptionObjType))
	require.NoError(t, err)
	assert.Nil(t, unknown)

	_, err = expandBdFwOptions(context.Background(), optionList(t, buildDefinitionOptionModel{
		DefinitionID: types.StringValue("not-a-guid"), Enabled: types.BoolValue(true), Inputs: types.MapNull(types.StringType),
	}))
	assert.Error(t, err)
}

func TestFlattenOptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	id := uuid.MustParse(testOptionID)
	api := &[]build.BuildOption{{
		Definition: &build.BuildOptionDefinitionReference{Id: &id}, Enabled: converter.Bool(true),
		Inputs: &map[string]string{"branchFilters": `["+refs/heads/*"]`, "extra": "service-added"},
	}}

	// No prior value (import, or the plan was unknown): every input the service reports is shown.
	got, err := flattenBdFwOptions(ctx, api, types.ListNull(bdFwOptionObjType))
	require.NoError(t, err)
	var models []buildDefinitionOptionModel
	require.False(t, got.ElementsAs(ctx, &models, false).HasError())
	assert.Equal(t, testOptionID, models[0].DefinitionID.ValueString())
	assert.True(t, models[0].Enabled.ValueBool())
	assert.Len(t, models[0].Inputs.Elements(), 2)

	// A configured set of inputs is matched by option id and only those keys are tracked.
	prior := optionList(t, buildDefinitionOptionModel{
		DefinitionID: types.StringValue(testOptionID), Enabled: types.BoolValue(true),
		Inputs: strMap(t, map[string]string{"branchFilters": "x"}),
	})
	got, err = flattenBdFwOptions(ctx, api, prior)
	require.NoError(t, err)
	require.False(t, got.ElementsAs(ctx, &models, false).HasError())
	inputs, err := bdFwStringsFromMap(ctx, models[0].Inputs)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"branchFilters": `["+refs/heads/*"]`}, inputs, "the service's value is read back")

	none, err := flattenBdFwOptions(ctx, nil, prior)
	require.NoError(t, err)
	assert.Empty(t, none.Elements(), "out-of-band removal of every option is drift")
	assert.False(t, none.IsNull())

	_, err = flattenBdFwOptions(ctx, &[]build.BuildOption{{Enabled: converter.Bool(true)}}, prior)
	assert.Error(t, err, "an option without an id is an error, never skipped")
}

func TestDefinitionProperties_BothShapes(t *testing.T) {
	t.Parallel()
	got := bdFwDefinitionProperties(map[string]interface{}{
		"a": map[string]interface{}{"$type": "System.String", "$value": "1"},
		"b": "2",
		"c": map[string]interface{}{"$type": "System.Int32", "$value": float64(3)},
	})
	assert.Equal(t, map[string]string{"a": "1", "b": "2", "c": "3"}, got)
	assert.Equal(t, map[string]string{"x": "y"}, bdFwDefinitionProperties(map[string]string{"x": "y"}))
	assert.Nil(t, bdFwDefinitionProperties(nil))
}

func TestExpandAndFlattenProperties(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	m := newTestModel(t)
	m.Properties = strMap(t, map[string]string{"owner": "platform"})
	def, err := (&BuildDefinitionResource{}).expandBuildDefinitionFw(ctx, m, "")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"owner": "platform"}, def.Properties)

	unset, err := (&BuildDefinitionResource{}).expandBuildDefinitionFw(ctx, newTestModel(t), "")
	require.NoError(t, err)
	assert.Nil(t, unset.Properties, "an unknown bag is not sent")

	api := apiDefinition()
	api.Properties = map[string]interface{}{"owner": map[string]interface{}{"$type": "System.String", "$value": "platform"}}
	back := newTestModel(t)
	require.NoError(t, flattenBdFwDefinition(ctx, api, "proj-guid", &back))
	got, err := bdFwStringsFromMap(ctx, back.Properties)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"owner": "platform"}, got)

	empty := newTestModel(t)
	require.NoError(t, flattenBdFwDefinition(ctx, apiDefinition(), "proj-guid", &empty))
	assert.True(t, empty.Properties.IsNull(), "no properties resolves to null, never unknown")
}

// ── retention (build-011..017) ───────────────────────────────────────────────

func retentionList(t *testing.T) types.List {
	t.Helper()
	return objList(t, bdFwRetentionObjType, buildDefinitionRetentionRuleModel{
		Branches: strList(t, "+refs/heads/main"), Artifacts: strList(t, "drop"), ArtifactTypesToDelete: strList(t, "FilePath"),
		DaysToKeep: types.Int64Value(7), MinimumToKeep: types.Int64Value(2),
		DeleteBuildRecord: types.BoolValue(false), DeleteTestResults: types.BoolValue(false),
	})
}

func TestRetentionRules_RoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rules, err := expandBdFwRetentionRules(ctx, retentionList(t))
	require.NoError(t, err)
	require.Len(t, *rules, 1)
	r := (*rules)[0]
	assert.Equal(t, []string{"+refs/heads/main"}, *r.Branches)
	assert.Equal(t, []string{"drop"}, *r.Artifacts)
	assert.Equal(t, []string{"FilePath"}, *r.ArtifactTypesToDelete)
	assert.Equal(t, 7, *r.DaysToKeep)
	assert.Equal(t, 2, *r.MinimumToKeep)
	assert.False(t, *r.DeleteBuildRecord, "false is a value, not unset")
	assert.False(t, *r.DeleteTestResults)

	back, err := flattenBdFwRetentionRules(ctx, rules)
	require.NoError(t, err)
	assert.True(t, back.Equal(retentionList(t)), "flatten(expand(x)) == x")
}

func TestRetentionRules_UnsetAttributesAreLeftToTheService(t *testing.T) {
	t.Parallel()
	list := objList(t, bdFwRetentionObjType, buildDefinitionRetentionRuleModel{
		Branches: types.ListUnknown(types.StringType), Artifacts: types.ListNull(types.StringType),
		ArtifactTypesToDelete: types.ListUnknown(types.StringType), DaysToKeep: types.Int64Value(5),
		MinimumToKeep: types.Int64Unknown(), DeleteBuildRecord: types.BoolUnknown(), DeleteTestResults: types.BoolNull(),
	})
	rules, err := expandBdFwRetentionRules(context.Background(), list)
	require.NoError(t, err)
	r := (*rules)[0]
	assert.Nil(t, r.Branches)
	assert.Nil(t, r.Artifacts)
	assert.Nil(t, r.MinimumToKeep)
	assert.Nil(t, r.DeleteBuildRecord)
	assert.Equal(t, 5, *r.DaysToKeep)
}

func TestRetentionRules_NoneFlattensToAnEmptyList(t *testing.T) {
	t.Parallel()
	got, err := flattenBdFwRetentionRules(context.Background(), nil)
	require.NoError(t, err)
	assert.False(t, got.IsNull())
	assert.Empty(t, got.Elements())
}

func TestValidateRetention_NeedsAClassicPipeline(t *testing.T) {
	t.Parallel()
	jobs := objList(t, bdFwJobObjType, completeJob(buildDefinitionJobModel{}))
	noJobs := types.ListValueMust(bdFwJobObjType, []attr.Value{})
	none := types.ListValueMust(bdFwRetentionObjType, []attr.Value{})

	assert.False(t, bdFwValidateRetention(retentionList(t), jobs).HasError())
	assert.False(t, bdFwValidateRetention(none, noJobs).HasError(), "no rule, nothing to reject")
	assert.False(t, bdFwValidateRetention(retentionList(t), types.ListUnknown(bdFwJobObjType)).HasError())
	assert.False(t, bdFwValidateRetention(types.ListUnknown(bdFwRetentionObjType), noJobs).HasError())
	d := bdFwValidateRetention(retentionList(t), noJobs)
	require.True(t, d.HasError(), "the service silently drops retention rules of a YAML pipeline")
	assert.Contains(t, d.Errors()[0].Detail(), "silently drops")
	assert.True(t, bdFwValidateRetention(retentionList(t), types.ListNull(bdFwJobObjType)).HasError())
}

// ── process_parameters (build-021..023) ──────────────────────────────────────

func processParamsList(t *testing.T) types.List {
	t.Helper()
	input := buildDefinitionProcessInputModel{
		Name: types.StringValue("env"), Label: types.StringValue("Environment"), Type: types.StringValue("pickList"),
		DefaultValue: types.StringValue("dev"), GroupName: types.StringValue("deploy"), HelpMarkdown: types.StringValue("pick one"),
		VisibleRule: types.StringValue("mode = full"), Required: types.BoolValue(true),
		Aliases: strList(t, "environment"), Options: strMap(t, map[string]string{"dev": "Development", "prod": "Production"}),
		Properties: strMap(t, map[string]string{"editable": "true"}),
		Validation: objList(t, bdFwInputValidationObjType, buildDefinitionInputValidationModel{
			Expression: types.StringValue("isIn(value, 'dev', 'prod')"), Message: types.StringValue("dev or prod"),
		}),
	}
	minimal := buildDefinitionProcessInputModel{
		Name: types.StringValue("flag"), Label: types.StringNull(), Type: types.StringNull(), DefaultValue: types.StringNull(),
		GroupName: types.StringNull(), HelpMarkdown: types.StringNull(), VisibleRule: types.StringNull(), Required: types.BoolNull(),
		Aliases: types.ListNull(types.StringType), Options: types.MapNull(types.StringType), Properties: types.MapNull(types.StringType),
		Validation: types.ListValueMust(bdFwInputValidationObjType, []attr.Value{}),
	}
	source := buildDefinitionSourceDefinitionModel{
		AuthKey: types.StringNull(), Endpoint: types.StringNull(), KeySelector: types.StringValue("$.id"),
		Selector: types.StringValue("$.items"), Target: types.StringValue("env"),
	}
	binding := buildDefinitionDataSourceBindingModel{
		DataSourceName: types.StringValue("Projects"), Target: types.StringValue("env"), EndpointID: types.StringValue("e-1"),
		EndpointURL: types.StringValue("https://example.invalid"), RequestVerb: types.StringValue("GET"),
		RequestContent: types.StringNull(), ResultSelector: types.StringValue("jsonpath:$.value[*]"), ResultTemplate: types.StringNull(),
		InitialContextTemplate: types.StringNull(), CallbackContextTemplate: types.StringNull(), CallbackRequiredTemplate: types.StringNull(),
		Parameters: strMap(t, map[string]string{"top": "10"}),
		Headers:    objList(t, bdFwHeaderObjType, buildDefinitionHeaderModel{Name: types.StringValue("Authorization"), Value: types.StringValue("secret")}),
	}
	return objList(t, bdFwProcessParametersObjType, buildDefinitionProcessParametersModel{
		Inputs:             objList(t, bdFwProcessInputObjType, input, minimal),
		SourceDefinitions:  objList(t, bdFwSourceDefinitionObjType, source),
		DataSourceBindings: objList(t, bdFwDataSourceBindingObjType, binding),
	})
}

func TestProcessParameters_ExpandSendsEverySetField(t *testing.T) {
	t.Parallel()
	pp, err := expandBdFwProcessParameters(context.Background(), processParamsList(t))
	require.NoError(t, err)
	require.Len(t, *pp.Inputs, 2)
	in := (*pp.Inputs)[0]
	assert.Equal(t, "env", *in.Name)
	assert.Equal(t, "Environment", *in.Label)
	assert.Equal(t, "pickList", *in.Type)
	assert.Equal(t, "dev", *in.DefaultValue)
	assert.Equal(t, "deploy", *in.GroupName)
	assert.Equal(t, "pick one", *in.HelpMarkDown)
	assert.Equal(t, "mode = full", *in.VisibleRule)
	assert.True(t, *in.Required)
	assert.Equal(t, []string{"environment"}, *in.Aliases)
	assert.Equal(t, map[string]string{"dev": "Development", "prod": "Production"}, *in.Options)
	assert.Equal(t, map[string]string{"editable": "true"}, *in.Properties)
	assert.Equal(t, "isIn(value, 'dev', 'prod')", *in.Validation.Expression)
	assert.Equal(t, "dev or prod", *in.Validation.Message)

	flag := (*pp.Inputs)[1]
	assert.Nil(t, flag.Label)
	assert.Nil(t, flag.Required)
	assert.Nil(t, flag.Aliases)
	assert.Nil(t, flag.Validation)

	require.Len(t, *pp.SourceDefinitions, 1)
	assert.Equal(t, "$.items", *(*pp.SourceDefinitions)[0].Selector)
	require.Len(t, *pp.DataSourceBindings, 1)
	b := (*pp.DataSourceBindings)[0]
	assert.Equal(t, "Projects", *b.DataSourceName)
	assert.Equal(t, "e-1", *b.EndpointId)
	assert.Equal(t, map[string]string{"top": "10"}, *b.Parameters)
	require.Len(t, *b.Headers, 1)
	assert.Equal(t, "Authorization", *(*b.Headers)[0].Name)
}

func TestProcessParameters_RoundTripThroughTheServiceShape(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prior := processParamsList(t)
	pp, err := expandBdFwProcessParameters(ctx, prior)
	require.NoError(t, err)

	// The service echoes empty aliases and properties for an input that set none, defaults an
	// input's type to "string" and reports the fields of a source it was not given as "".
	flag := &(*pp.Inputs)[1]
	flag.Aliases = &[]string{}
	flag.Properties = &map[string]string{}
	flag.Type = converter.String("string")
	(*pp.SourceDefinitions)[0].AuthKey = converter.String("")
	(*pp.SourceDefinitions)[0].Endpoint = converter.String("")

	// The plan holds "(known after apply)" for the type the configuration left out.
	var blocks []buildDefinitionProcessParametersModel
	require.False(t, prior.ElementsAs(ctx, &blocks, false).HasError())
	var inputs []buildDefinitionProcessInputModel
	require.False(t, blocks[0].Inputs.ElementsAs(ctx, &inputs, false).HasError())
	inputs[1].Type = types.StringUnknown()
	blocks[0].Inputs = objList(t, bdFwProcessInputObjType, inputs...)
	planned := objList(t, bdFwProcessParametersObjType, blocks[0])
	sources := []buildDefinitionSourceDefinitionModel{}
	require.False(t, blocks[0].SourceDefinitions.ElementsAs(ctx, &sources, false).HasError())

	back, err := flattenBdFwProcessParameters(ctx, pp, planned)
	require.NoError(t, err)
	inputs[1].Type = types.StringValue("string")
	blocks[0].Inputs = objList(t, bdFwProcessInputObjType, inputs...)
	want := objList(t, bdFwProcessParametersObjType, blocks[0])
	assert.True(t, back.Equal(want), "echoed empty collections and strings fold back to the configured null\nwant %s\ngot  %s", want, back)

	// An import has no prior value: every field the service reports is shown.
	imported, err := flattenBdFwProcessParameters(ctx, pp, types.ListNull(bdFwProcessParametersObjType))
	require.NoError(t, err)
	require.Len(t, imported.Elements(), 1)
	assert.True(t, imported.Equal(want), "the imported shape equals the planned one, so an import verifies")
}

func TestProcessParameters_NoneIsNoBlock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, api := range []*distributedtaskcommon.ProcessParameters{nil, {}, {Inputs: &[]distributedtaskcommon.TaskInputDefinitionBase{}}} {
		got, err := flattenBdFwProcessParameters(ctx, api, types.ListNull(bdFwProcessParametersObjType))
		require.NoError(t, err)
		assert.False(t, got.IsNull())
		assert.Empty(t, got.Elements())
	}
	none, err := expandBdFwProcessParameters(ctx, types.ListValueMust(bdFwProcessParametersObjType, []attr.Value{}))
	require.NoError(t, err)
	assert.Nil(t, none)
}

// ── write path: new settings reach the API and come back from the write response ──

func fullParityPlan(t *testing.T) buildDefinitionModel {
	t.Helper()
	m := withRepo(t, newTestModel(t), func(r *buildDefinitionRepositoryModel) {
		r.CheckoutSubmodules = types.BoolValue(true)
		r.Clean = types.StringValue("true")
		r.RootFolder = types.StringValue("$/zz")
		r.Properties = strMap(t, map[string]string{"fetchDepth": "3"})
	})
	m.SkipFirstRun = types.BoolValue(true)
	m.Properties = strMap(t, map[string]string{"owner": "platform"})
	m.Option = optionList(t, buildDefinitionOptionModel{
		DefinitionID: types.StringValue(testOptionID), Enabled: types.BoolValue(true),
		Inputs: strMap(t, map[string]string{"branchFilters": `["+refs/heads/main"]`}),
	})
	m.RetentionRule = types.ListValueMust(bdFwRetentionObjType, []attr.Value{})
	m.ProcessParameters = processParamsList(t)
	m.Quality = types.StringUnknown()
	return m
}

func parityResponse(t *testing.T, name string, revision int) *build.BuildDefinition {
	def := apiDefinition()
	def.Name = converter.String(name)
	def.Revision = converter.Int(revision)
	def.Repository.Clean = converter.String("true")
	def.Repository.CheckoutSubmodules = converter.Bool(true)
	def.Repository.RootFolder = converter.String("$/zz")
	def.Repository.Properties = &map[string]string{"connectedServiceId": "", "reportBuildStatus": "true", "fetchDepth": "3"}
	def.Properties = map[string]interface{}{"owner": map[string]interface{}{"$type": "System.String", "$value": "platform"}}
	id := uuid.MustParse(testOptionID)
	def.Options = &[]build.BuildOption{{
		Definition: &build.BuildOptionDefinitionReference{Id: &id}, Enabled: converter.Bool(true),
		Inputs: &map[string]string{"branchFilters": `["+refs/heads/main"]`},
	}}
	pp, err := expandBdFwProcessParameters(context.Background(), processParamsList(t))
	require.NoError(t, err)
	(*pp.Inputs)[1].Aliases = &[]string{}
	(*pp.Inputs)[1].Properties = &map[string]string{}
	def.ProcessParameters = pp
	def.Queue.Id = converter.Int(1917)
	def.Quality = &build.DefinitionQualityValues.Definition
	return def
}

func TestCreate_NewSettingsReachTheAPIAndStateComesFromTheResponse(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema

	var sent *build.BuildDefinition
	m.EXPECT().CreateDefinition(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.CreateDefinitionArgs) (*build.BuildDefinition, error) {
			sent = a.Definition
			return parityResponse(t, "pipeline", 1), nil
		})

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: bdNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: bdRaw(t, fullParityPlan(t))}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	assert.Equal(t, map[string]string{"owner": "platform"}, sent.Properties)
	assert.Equal(t, "true", *sent.Repository.Clean)
	require.Len(t, *sent.Options, 1)
	require.Len(t, *sent.ProcessParameters.Inputs, 2)

	assert.True(t, resp.State.Raw.IsFullyKnown(), "no attribute may be left unknown after apply")
	var got buildDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(1917), got.QueueID.ValueInt64())
	assert.Equal(t, "definition", got.Quality.ValueString())
	assert.True(t, got.LatestCompletedBuild.IsNull(), "a new definition has no completed build, and the attribute is never left unknown")
	assert.True(t, got.ProcessParameters.Equal(processParamsList(t)))
	props, err := bdFwStringsFromMap(context.Background(), got.Properties)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"owner": "platform"}, props)
}

// Update takes its state from the write response: a stale read (the previous revision, without
// the change) is never consulted.
func TestUpdate_NewSettingsComeFromTheWriteResponseNotAStaleRead(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema

	prior := fullParityPlan(t)
	prior.ID = types.StringValue("11")
	prior.Revision = types.Int64Value(1)
	prior.LatestBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	prior.LatestCompletedBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	require.NoError(t, flattenBdFwDefinition(context.Background(), parityResponse(t, "pipeline", 1), "proj-guid", &prior))

	plan := prior
	plan.Revision = types.Int64Unknown()
	plan.Properties = strMap(t, map[string]string{"owner": "security"})
	plan.Option = optionList(t, buildDefinitionOptionModel{
		DefinitionID: types.StringValue(testOptionID), Enabled: types.BoolValue(false),
		Inputs: strMap(t, map[string]string{"branchFilters": `["+refs/heads/main"]`}),
	})

	updated := parityResponse(t, "pipeline", 2)
	updated.Properties = map[string]interface{}{"owner": map[string]interface{}{"$type": "System.String", "$value": "security"}}
	(*updated.Options)[0].Enabled = converter.Bool(false)
	// No GetDefinition expectation: a read straight after the write could still return revision 1.
	m.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.UpdateDefinitionArgs) (*build.BuildDefinition, error) {
			assert.Equal(t, map[string]string{"owner": "security"}, a.Definition.Properties)
			assert.False(t, *(*a.Definition.Options)[0].Enabled)
			return updated, nil
		})

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: bdRaw(t, prior)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: bdRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: bdRaw(t, prior)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsFullyKnown())

	var got buildDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(2), got.Revision.ValueInt64())
	props, err := bdFwStringsFromMap(context.Background(), got.Properties)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"owner": "security"}, props)
	var opts []buildDefinitionOptionModel
	require.False(t, got.Option.ElementsAs(context.Background(), &opts, false).HasError())
	assert.False(t, opts[0].Enabled.ValueBool())
}
