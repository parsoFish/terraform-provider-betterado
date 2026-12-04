//go:build all || resource_build_definition_framework

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func scheduleTestSet(t *testing.T, days ...string) types.Set {
	t.Helper()
	s, diags := types.SetValueFrom(context.Background(), types.StringType, append([]string{}, days...))
	require.False(t, diags.HasError(), "%s", diags)
	return s
}

func scheduleTestModel(t *testing.T, days []string, hours, minutes int64, zone string) buildDefinitionScheduleModel {
	t.Helper()
	return buildDefinitionScheduleModel{
		BranchFilter:            filterList(t, []string{"refs/heads/main"}, []string{"refs/heads/old"}),
		DaysToBuild:             scheduleTestSet(t, days...),
		ScheduleOnlyWithChanges: types.BoolValue(false),
		StartHours:              types.Int64Value(hours),
		StartMinutes:            types.Int64Value(minutes),
		TimeZoneID:              types.StringValue(zone),
		ScheduleJobID:           types.StringUnknown(),
	}
}

// build-025..030: every schedule field is sent, and all schedules share one trigger.
func TestScheduleTrigger_ExpandSendsEveryField(t *testing.T) {
	t.Parallel()
	list := objList(
		t, bdFwScheduleObjType,
		scheduleTestModel(t, []string{"Mon", "Wed", "Fri"}, 5, 30, "Pacific Standard Time"),
		scheduleTestModel(t, []string{"Sun"}, 23, 59, "UTC"),
	)
	trigger, err := expandBdFwScheduleTrigger(context.Background(), list)
	require.NoError(t, err)
	require.NotNil(t, trigger)
	assert.Equal(t, "schedule", trigger["triggerType"])

	schedules := trigger["schedules"].([]interface{})
	require.Len(t, schedules, 2)
	first := schedules[0].(map[string]interface{})
	assert.Equal(t, 1|1<<2|1<<4, first["daysToBuild"], "Mon, Wed and Fri are bits 0, 2 and 4")
	assert.Equal(t, 5, first["startHours"])
	assert.Equal(t, 30, first["startMinutes"])
	assert.Equal(t, "Pacific Standard Time", first["timeZoneId"])
	assert.Equal(t, false, first["scheduleOnlyWithChanges"])
	assert.Equal(t, []string{"+refs/heads/main", "-refs/heads/old"}, first["branchFilters"])
	assert.NotContains(t, first, "scheduleJobId", "the service assigns the job")
	assert.Equal(t, 1<<6, schedules[1].(map[string]interface{})["daysToBuild"])
}

func TestScheduleTrigger_NoScheduleSendsNoTrigger(t *testing.T) {
	t.Parallel()
	for name, list := range map[string]types.List{
		"null":  types.ListNull(bdFwScheduleObjType),
		"empty": types.ListValueMust(bdFwScheduleObjType, nil),
	} {
		trigger, err := expandBdFwScheduleTrigger(context.Background(), list)
		require.NoError(t, err, name)
		assert.Nil(t, trigger, name)
	}
}

// build-025..031: the service reply is mapped back, including the job it assigned.
func TestScheduleTrigger_FlattenReadsEveryField(t *testing.T) {
	t.Parallel()
	ms := map[string]interface{}{
		"triggerType": "schedule",
		"schedules": []interface{}{
			map[string]interface{}{
				"branchFilters": []interface{}{"+refs/heads/main", "-refs/heads/old"}, "daysToBuild": float64(21),
				"scheduleJobId": "11111111-2222-3333-4444-555555555555", "scheduleOnlyWithChanges": false,
				"startHours": float64(5), "startMinutes": float64(30), "timeZoneId": "Pacific Standard Time",
			},
		},
	}
	got, err := bdFwFlattenScheduleTrigger(context.Background(), ms)
	require.NoError(t, err)
	require.Len(t, got, 1)
	s := got[0]
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", s.ScheduleJobID.ValueString())
	assert.False(t, s.ScheduleOnlyWithChanges.ValueBool())
	assert.Equal(t, int64(5), s.StartHours.ValueInt64())
	assert.Equal(t, int64(30), s.StartMinutes.ValueInt64())
	assert.Equal(t, "Pacific Standard Time", s.TimeZoneID.ValueString())
	assert.True(t, s.DaysToBuild.Equal(scheduleTestSet(t, "Mon", "Wed", "Fri")), "21 is Mon, Wed, Fri: %s", s.DaysToBuild)
	assert.True(t, s.BranchFilter.Equal(filterList(t, []string{"refs/heads/main"}, []string{"refs/heads/old"})))
}

func TestScheduleDaysFromAPI(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		raw  interface{}
		want []string
	}{
		"number":       {float64(3), []string{"Mon", "Tue"}},
		"int":          {127, []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}},
		"one name":     {"saturday", []string{"Sat"}},
		"name list":    {"monday, thursday", []string{"Mon", "Thu"}},
		"all":          {"all", []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}},
		"none":         {"none", []string{}},
		"zero":         {float64(0), []string{}},
		"mixed case":   {"Sunday,Monday", []string{"Mon", "Sun"}},
		"abbreviation": {"Mon", []string{"Mon"}},
	} {
		got, err := bdFwScheduleDaysFromAPI(tc.raw)
		require.NoError(t, err, name)
		assert.Equal(t, tc.want, got, name)
	}
	_, err := bdFwScheduleDaysFromAPI("someday")
	assert.Error(t, err, "an unknown day name is an error, not silently dropped")
	_, err = bdFwScheduleDaysFromAPI(true)
	assert.Error(t, err)
}

func TestScheduleFlatten_NoScheduleTriggerIsAnEmptyList(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	require.NoError(t, (&BuildDefinitionResource{}).flattenTriggersIntoModel(context.Background(), []interface{}{}, &m))
	assert.False(t, m.Schedules.IsNull(), "out-of-band removal must show as a difference, not null")
	assert.Empty(t, m.Schedules.Elements())
}

// The validators reject what the service rejects.
func TestScheduleSchema_ValidatorsRejectBadValues(t *testing.T) {
	t.Parallel()
	block, ok := bdFwSchedulesBlock().(schema.ListNestedBlock)
	require.True(t, ok)
	attrs := block.NestedObject.Attributes

	assert.Contains(t, block.NestedObject.Blocks, "branch_filter")
	filter := block.NestedObject.Blocks["branch_filter"].(schema.ListNestedBlock)
	require.NotEmpty(t, filter.Validators, "the service rejects a schedule without a branch filter")
	rejects := func(l types.List) bool {
		for _, v := range filter.Validators {
			resp := &validator.ListResponse{}
			v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: l}, resp)
			if resp.Diagnostics.HasError() {
				return true
			}
		}
		return false
	}
	assert.True(t, rejects(types.ListValueMust(bdFwFilterObjType, nil)), "no branch filter")
	assert.False(t, rejects(filterList(t, []string{"refs/heads/main"}, nil)))

	runInt := func(name string, v int64) bool {
		for _, val := range attrs[name].(schema.Int64Attribute).Validators {
			resp := &validator.Int64Response{}
			val.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(v)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, runInt("start_hours", 0))
	assert.True(t, runInt("start_hours", 23))
	assert.False(t, runInt("start_hours", 24))
	assert.False(t, runInt("start_hours", -1))
	assert.True(t, runInt("start_minutes", 59))
	assert.False(t, runInt("start_minutes", 60))

	runString := func(name, v string) bool {
		for _, val := range attrs[name].(schema.StringAttribute).Validators {
			resp := &validator.StringResponse{}
			val.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, runString("time_zone_id", "UTC"))
	assert.True(t, runString("time_zone_id", "Pacific Standard Time"))
	assert.False(t, runString("time_zone_id", "Mars/Olympus"))
	assert.False(t, runString("time_zone_id", ""))

	runSet := func(v types.Set) bool {
		for _, val := range attrs["days_to_build"].(schema.SetAttribute).Validators {
			resp := &validator.SetResponse{}
			val.ValidateSet(context.Background(), validator.SetRequest{ConfigValue: v}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, runSet(scheduleTestSet(t, "Mon", "Sun")))
	assert.False(t, runSet(scheduleTestSet(t)), "a schedule needs at least one day")
	assert.False(t, runSet(scheduleTestSet(t, "Monday")), "days are the three-letter names")
}

// ── write path: schedules, tags and variable groups, state from the write response ─────────

func scheduleWriteResponse() *build.BuildDefinition {
	def := apiDefinition()
	// The service ignores tags in a definition write: the response carries none.
	def.VariableGroups = &[]build.VariableGroup{{Id: converter.Int(8), Name: converter.String("grp")}, {Id: converter.Int(3)}}
	def.Uri = converter.String("vstfs:///Build/Definition/11")
	typ := build.DefinitionTypeValues.Build
	def.Type = &typ
	def.Links = map[string]interface{}{"web": map[string]interface{}{"href": "https://dev.example.invalid/p/_build/definition?definitionId=11"}}
	def.Triggers = &[]interface{}{map[string]interface{}{
		"triggerType": "schedule",
		"schedules": []interface{}{map[string]interface{}{
			"branchFilters": []interface{}{"+refs/heads/main"}, "daysToBuild": "monday, friday",
			"scheduleJobId": "11111111-2222-3333-4444-555555555555", "scheduleOnlyWithChanges": true,
			"startHours": float64(6), "startMinutes": float64(15), "timeZoneId": "UTC",
		}},
	}}
	return def
}

func scheduleWritePlan(t *testing.T) buildDefinitionModel {
	t.Helper()
	m := newTestModel(t)
	sched := scheduleTestModel(t, []string{"Mon", "Fri"}, 6, 15, "UTC")
	sched.ScheduleOnlyWithChanges = types.BoolValue(true)
	sched.BranchFilter = filterList(t, []string{"refs/heads/main"}, nil)
	m.Schedules = objList(t, bdFwScheduleObjType, sched)
	m.Tags = scheduleTestSet(t, "release", "nightly")
	vg, diags := types.SetValueFrom(context.Background(), types.Int64Type, []int64{8, 3})
	require.False(t, diags.HasError(), "%s", diags)
	m.VariableGroups = vg
	return m
}

// Create sends the schedule, tags and variable groups and builds state from the reply alone: the
// mock has no GetDefinition expectation, so a read straight after the write would fail the test.
func TestCreate_SchedulesTagsAndVariableGroupsComeFromTheWriteResponse(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema

	var sent *build.BuildDefinition
	m.EXPECT().CreateDefinition(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.CreateDefinitionArgs) (*build.BuildDefinition, error) {
			sent = a.Definition
			return scheduleWriteResponse(), nil
		})
	m.EXPECT().UpdateDefinitionTags(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.UpdateDefinitionTagsArgs) (*[]string, error) {
			assert.Equal(t, 11, *a.DefinitionId)
			assert.Equal(t, []string{"nightly", "release"}, *a.UpdateParameters.TagsToAdd)
			assert.Nil(t, a.UpdateParameters.TagsToRemove)
			return &[]string{"release", "nightly"}, nil
		})

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: bdNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: bdRaw(t, scheduleWritePlan(t))}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	assert.Nil(t, sent.Tags, "tags are not part of a definition write: the service ignores them")
	require.NotNil(t, sent.VariableGroups)
	require.Len(t, *sent.VariableGroups, 2)
	assert.Equal(t, 3, *(*sent.VariableGroups)[0].Id, "variable groups are sent by id, sorted")
	require.NotNil(t, sent.Triggers)
	require.Len(t, *sent.Triggers, 1)

	assert.True(t, resp.State.Raw.IsFullyKnown(), "no attribute may be left unknown after apply")
	var got buildDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "vstfs:///Build/Definition/11", got.URI.ValueString())
	assert.Equal(t, "build", got.Type.ValueString())
	assert.Equal(t, "https://dev.example.invalid/p/_build/definition?definitionId=11", got.WebURL.ValueString())
	assert.Empty(t, got.YamlErrors.Elements())
	assert.True(t, got.Tags.Equal(scheduleTestSet(t, "nightly", "release")))
	var groups []int64
	require.False(t, got.VariableGroups.ElementsAs(context.Background(), &groups, false).HasError())
	assert.ElementsMatch(t, []int64{3, 8}, groups)
	var schedules []buildDefinitionScheduleModel
	require.False(t, got.Schedules.ElementsAs(context.Background(), &schedules, false).HasError())
	require.Len(t, schedules, 1)
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", schedules[0].ScheduleJobID.ValueString())
	assert.True(t, schedules[0].DaysToBuild.Equal(scheduleTestSet(t, "Mon", "Fri")))
}

// Removing the variable groups from the configuration sends an empty list: the write replaces
// the definition, so omitting it would leave the old groups in place.
func TestExpand_UnsetVariableGroupsAreSentEmpty(t *testing.T) {
	t.Parallel()
	r := &BuildDefinitionResource{}
	m := newTestModel(t)
	def, err := r.expandBuildDefinitionFw(context.Background(), m, "")
	require.NoError(t, err)
	require.NotNil(t, def.VariableGroups)
	assert.Empty(t, *def.VariableGroups)
	assert.Nil(t, def.Triggers, "no schedule block, no trigger")
}

func TestFlattenReferences_AbsentValuesAreNullNotEmpty(t *testing.T) {
	t.Parallel()
	m := newTestModel(t)
	require.NoError(t, flattenBdFwDefinition(context.Background(), apiDefinition(), "proj-guid", &m))
	assert.True(t, m.Tags.IsNull())
	assert.True(t, m.VariableGroups.IsNull())
	assert.True(t, m.WebURL.IsNull(), "no _links, no portal URL")
	assert.False(t, m.YamlErrors.IsNull())
	assert.Empty(t, m.YamlErrors.Elements())

	// An explicit empty set in the plan stays an empty set.
	m = newTestModel(t)
	m.Tags = types.SetValueMust(types.StringType, nil)
	require.NoError(t, flattenBdFwDefinition(context.Background(), apiDefinition(), "proj-guid", &m))
	assert.False(t, m.Tags.IsNull())
	assert.Empty(t, m.Tags.Elements())
}

// build-091: the service's YAML errors are exported, from the decoded map or the typed process.
func TestYamlErrors_ReadsProcessErrors(t *testing.T) {
	t.Parallel()
	fromMap := bdFwYamlErrors(map[string]interface{}{"type": float64(2), "errors": []interface{}{"line 3: bad", "line 9: worse"}})
	assert.Equal(t, 2, len(fromMap.Elements()))
	errs := []string{"typed error"}
	fromTyped := bdFwYamlErrors(&build.YamlProcess{Errors: &errs})
	assert.Equal(t, 1, len(fromTyped.Elements()))
	assert.Empty(t, bdFwYamlErrors(map[string]interface{}{"type": float64(2)}).Elements())
	assert.Empty(t, bdFwYamlErrors(nil).Elements())
}

func TestDefinitionWebURL(t *testing.T) {
	t.Parallel()
	assert.True(t, bdFwDefinitionWebURL(nil).IsNull())
	assert.True(t, bdFwDefinitionWebURL(map[string]interface{}{"web": "not an object"}).IsNull())
	assert.True(t, bdFwDefinitionWebURL(map[string]interface{}{"web": map[string]interface{}{}}).IsNull())
	assert.Equal(t, "https://x", bdFwDefinitionWebURL(map[string]interface{}{"web": map[string]interface{}{"href": "https://x"}}).ValueString())
}

func TestSchemaDeclaresReferencesAndSchedules(t *testing.T) {
	t.Parallel()
	s := bdSchema(t).Schema
	for _, a := range []string{"tags", "variable_groups"} {
		require.Contains(t, s.Attributes, a)
		assert.True(t, s.Attributes[a].IsOptional(), "%s is writable", a)
		assert.False(t, s.Attributes[a].IsComputed(), "%s mirrors the configuration", a)
	}
	for _, a := range []string{"uri", "type", "web_url", "yaml_errors"} {
		require.Contains(t, s.Attributes, a)
		assert.True(t, s.Attributes[a].IsComputed(), "%s is reported by the service", a)
		assert.False(t, s.Attributes[a].IsOptional(), "%s is not settable", a)
	}
	assert.Contains(t, s.Blocks, "schedules")
}

func TestTagDiff(t *testing.T) {
	t.Parallel()
	add, remove := bdFwTagDiff([]string{"keep", "Old"}, []string{"keep", "new", "OLD"})
	assert.Equal(t, []string{"new"}, add)
	assert.Empty(t, remove, "tag names compare case-insensitively")
	add, remove = bdFwTagDiff([]string{"a", "b"}, nil)
	assert.Empty(t, add)
	assert.Equal(t, []string{"a", "b"}, remove)
	add, remove = bdFwTagDiff(nil, nil)
	assert.Empty(t, add)
	assert.Empty(t, remove)
}

func TestSyncTags_NoDifferenceMakesNoCall(t *testing.T) {
	r, _ := newBdResource(t) // the mock has no UpdateDefinitionTags expectation
	current := []string{"a"}
	got, err := syncBdFwTags(context.Background(), r.client.BuildClient, "p", 11, &current, []string{"a"})
	require.NoError(t, err)
	assert.Equal(t, []string{"a"}, got)
}

func TestSyncTags_AddsAndRemovesInOneCall(t *testing.T) {
	r, m := newBdResource(t)
	m.EXPECT().UpdateDefinitionTags(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.UpdateDefinitionTagsArgs) (*[]string, error) {
			assert.Equal(t, []string{"new"}, *a.UpdateParameters.TagsToAdd)
			assert.Equal(t, []string{"old"}, *a.UpdateParameters.TagsToRemove)
			return &[]string{"keep", "new"}, nil
		})
	current := []string{"keep", "old"}
	got, err := syncBdFwTags(context.Background(), r.client.BuildClient, "p", 11, &current, []string{"keep", "new"})
	require.NoError(t, err)
	assert.Equal(t, []string{"keep", "new"}, got)
}

func TestSyncTags_ServiceErrorIsReturned(t *testing.T) {
	r, m := newBdResource(t)
	m.EXPECT().UpdateDefinitionTags(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	_, err := syncBdFwTags(context.Background(), r.client.BuildClient, "p", 11, nil, []string{"a"})
	require.ErrorIs(t, err, assert.AnError)

	r, m = newBdResource(t)
	m.EXPECT().UpdateDefinitionTags(gomock.Any(), gomock.Any()).Return(nil, nil)
	_, err = syncBdFwTags(context.Background(), r.client.BuildClient, "p", 11, nil, []string{"a"})
	require.Error(t, err, "a reply without a tag list cannot become state")
}

// A failed tag write after a successful create still saves the new definition in state (so it is
// tainted, not orphaned) and reports the error.
func TestCreate_TagFailureKeepsTheCreatedDefinitionInState(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema
	m.EXPECT().CreateDefinition(gomock.Any(), gomock.Any()).Return(scheduleWriteResponse(), nil)
	m.EXPECT().UpdateDefinitionTags(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: bdNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: bdRaw(t, scheduleWritePlan(t))}}, resp)
	require.True(t, resp.Diagnostics.HasError())
	var got buildDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "11", got.ID.ValueString(), "the created definition is tracked")
	assert.True(t, got.Tags.IsNull(), "state does not claim tags the service never stored")
}

// Update: tags change through the tag route after the definition write.
func TestUpdate_TagsAreReconciledAfterTheWrite(t *testing.T) {
	r, m := newBdResource(t)
	s := bdSchema(t).Schema

	prior := scheduleWritePlan(t)
	prior.ID = types.StringValue("11")
	prior.LatestBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	prior.LatestCompletedBuild = types.ObjectNull(bdFwLatestBuildObjType.AttrTypes)
	require.NoError(t, flattenBdFwDefinition(context.Background(), scheduleWriteResponse(), "proj-guid", &prior))
	prior.Tags = scheduleTestSet(t, "nightly", "release")

	plan := prior
	plan.Tags = scheduleTestSet(t, "release", "weekly")
	plan.Revision = types.Int64Unknown()

	written := scheduleWriteResponse()
	written.Revision = converter.Int(4)
	written.Tags = &[]string{"nightly", "release"} // the new revision carries the previous tags
	m.EXPECT().UpdateDefinition(gomock.Any(), gomock.Any()).Return(written, nil)
	m.EXPECT().UpdateDefinitionTags(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.UpdateDefinitionTagsArgs) (*[]string, error) {
			assert.Equal(t, []string{"weekly"}, *a.UpdateParameters.TagsToAdd)
			assert.Equal(t, []string{"nightly"}, *a.UpdateParameters.TagsToRemove)
			return &[]string{"release", "weekly"}, nil
		})

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: bdRaw(t, prior)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: bdRaw(t, plan)},
		State: tfsdk.State{Schema: s, Raw: bdRaw(t, prior)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got buildDefinitionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Tags.Equal(scheduleTestSet(t, "release", "weekly")), "%s", got.Tags)
}
