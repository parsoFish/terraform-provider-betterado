//go:build all || resource_release_definition

package release

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// releaseDefinitionStringList builds a types.List of strings for the trigger tests.
func releaseDefinitionStringList(values ...string) types.List {
	elems := make([]attr.Value, len(values))
	for i, v := range values {
		elems[i] = types.StringValue(v)
	}
	return types.ListValueMust(types.StringType, elems)
}

// TestReleaseDefinitionTriggers_cdExtrasOnEveryCondition is the defect test for
// release-103: tags, use_build_definition_branch and create_release_on_build_tagging
// are trigger-wide attributes, so every branch condition carries them. Before the fix
// only the first condition did and a later branch silently lost its tag filter.
func TestReleaseDefinitionTriggers_cdExtrasOnEveryCondition(t *testing.T) {
	ctx := context.Background()

	cd := cdArtifactTriggerModel{
		ArtifactAlias: types.StringValue("_build"),
		BranchFilters: releaseDefinitionStringList("refs/heads/main", "refs/heads/dev"),
		TagFilter: types.ListValueMust(types.ObjectType{AttrTypes: tagFilterAttrTypes}, []attr.Value{
			types.ObjectValueMust(tagFilterAttrTypes, map[string]attr.Value{"tags": releaseDefinitionStringList("a", "b")}),
		}),
		UseBuildDefinitionBranch:    types.BoolValue(false),
		CreateReleaseOnBuildTagging: types.BoolValue(true),
	}

	conditions := expandCdArtifactTriggerConditionsFramework(ctx, cd)

	require.Len(t, conditions, 2)
	for i, branch := range []string{"refs/heads/main", "refs/heads/dev"} {
		assert.Equal(t, branch, conditions[i]["sourceBranch"])
		assert.Equal(t, []string{"a", "b"}, conditions[i]["tags"], "condition %d must carry the trigger-wide tags", i)
		assert.Equal(t, true, conditions[i]["createReleaseOnBuildTagging"], "condition %d must carry create_release_on_build_tagging", i)
	}
}

// releaseDefinitionTriggerList wraps one trigger object in the triggers list.
func releaseDefinitionTriggerList(t *testing.T, overrides map[string]attr.Value) types.List {
	t.Helper()
	values := map[string]attr.Value{
		"cd_artifact_trigger":     types.ListValueMust(types.ObjectType{AttrTypes: cdArtifactTriggerAttrTypes}, []attr.Value{}),
		"schedule_trigger":        types.ListValueMust(types.ObjectType{AttrTypes: scheduleTriggerAttrTypes}, []attr.Value{}),
		"source_repo_trigger":     types.ListValueMust(types.ObjectType{AttrTypes: sourceRepoTriggerAttrTypes}, []attr.Value{}),
		"container_image_trigger": types.ListValueMust(types.ObjectType{AttrTypes: containerImageTriggerAttrTypes}, []attr.Value{}),
		"pull_request_trigger":    types.ListValueMust(types.ObjectType{AttrTypes: pullRequestTriggerAttrTypes}, []attr.Value{}),
		"package_trigger":         types.ListValueMust(types.ObjectType{AttrTypes: releaseDefinitionPackageTriggerAttrTypes}, []attr.Value{}),
	}
	for k, v := range overrides {
		values[k] = v
	}
	obj, diags := types.ObjectValue(triggerAttrTypes, values)
	require.False(t, diags.HasError(), "trigger object: %s", diags)
	list, diags := types.ListValue(types.ObjectType{AttrTypes: triggerAttrTypes}, []attr.Value{obj})
	require.False(t, diags.HasError(), "trigger list: %s", diags)
	return list
}

// TestReleaseDefinitionTriggers_cdTriggerConditionsRoundTrip covers release-103 end to end:
// per-branch filters that differ are written one ArtifactFilter each and read back per branch.
func TestReleaseDefinitionTriggers_cdTriggerConditionsRoundTrip(t *testing.T) {
	ctx := context.Background()

	conditionType := types.ObjectType{AttrTypes: releaseDefinitionCdTriggerConditionAttrTypes}
	conditions := types.ListValueMust(conditionType, []attr.Value{
		types.ObjectValueMust(releaseDefinitionCdTriggerConditionAttrTypes, map[string]attr.Value{
			"source_branch":                   types.StringValue("refs/heads/main"),
			"tags":                            releaseDefinitionStringList("a"),
			"use_build_definition_branch":     types.BoolValue(false),
			"create_release_on_build_tagging": types.BoolValue(false),
		}),
		types.ObjectValueMust(releaseDefinitionCdTriggerConditionAttrTypes, map[string]attr.Value{
			"source_branch":                   types.StringValue("refs/heads/dev"),
			"tags":                            releaseDefinitionStringList("b", "c"),
			"use_build_definition_branch":     types.BoolValue(false),
			"create_release_on_build_tagging": types.BoolValue(true),
		}),
	})
	cd := types.ObjectValueMust(cdArtifactTriggerAttrTypes, map[string]attr.Value{
		"artifact_alias":                  types.StringValue("_build"),
		"branch_filters":                  types.ListUnknown(types.StringType),
		"tag_filter":                      types.ListUnknown(types.ObjectType{AttrTypes: tagFilterAttrTypes}),
		"use_build_definition_branch":     types.BoolUnknown(),
		"create_release_on_build_tagging": types.BoolUnknown(),
		"trigger_conditions":              conditions,
	})
	trig := releaseDefinitionTriggerList(t, map[string]attr.Value{
		"cd_artifact_trigger": types.ListValueMust(types.ObjectType{AttrTypes: cdArtifactTriggerAttrTypes}, []attr.Value{cd}),
	})

	raw, err := expandTriggersFramework(ctx, trig)
	require.NoError(t, err)
	require.Len(t, raw, 1)
	entry, ok := raw[0].(map[string]interface{})
	require.True(t, ok)
	sent, ok := entry["triggerConditions"].([]map[string]interface{})
	require.True(t, ok)
	require.Len(t, sent, 2)
	assert.Equal(t, "refs/heads/main", sent[0]["sourceBranch"])
	assert.Equal(t, []string{"a"}, sent[0]["tags"])
	assert.NotContains(t, sent[0], "createReleaseOnBuildTagging")
	assert.Equal(t, "refs/heads/dev", sent[1]["sourceBranch"])
	assert.Equal(t, []string{"b", "c"}, sent[1]["tags"])
	assert.Equal(t, true, sent[1]["createReleaseOnBuildTagging"])

	// The service echoes what was written; the same attributes come back per branch.
	flat, diags := flattenTriggersFramework(ctx, &raw)
	require.False(t, diags.HasError(), "%s", diags)
	var tm []triggerModel
	require.False(t, flat.ElementsAs(ctx, &tm, false).HasError())
	var cdModels []cdArtifactTriggerModel
	require.False(t, tm[0].CdArtifactTrigger.ElementsAs(ctx, &cdModels, false).HasError())
	require.Len(t, cdModels, 1)
	var back []releaseDefinitionCdTriggerConditionModel
	require.False(t, cdModels[0].TriggerConditions.ElementsAs(ctx, &back, false).HasError())
	require.Len(t, back, 2)
	assert.Equal(t, "refs/heads/dev", back[1].SourceBranch.ValueString())
	assert.True(t, back[1].CreateReleaseOnBuildTagging.ValueBool())
	var tagsBack []string
	require.False(t, back[1].Tags.ElementsAs(ctx, &tagsBack, false).HasError())
	assert.Equal(t, []string{"b", "c"}, tagsBack)
}

// TestReleaseDefinitionTriggers_scheduleJobID covers release-104: the server-assigned job id is read.
func TestReleaseDefinitionTriggers_scheduleJobID(t *testing.T) {
	ctx := context.Background()
	raw := []interface{}{map[string]interface{}{
		"triggerType": "schedule",
		"schedule": map[string]interface{}{
			"startHours": float64(3), "timeZoneId": "UTC", "daysToRelease": float64(62),
			"jobId": "09a6a844-f557-4b8b-a06a-18d9bf71244e",
		},
	}}

	flat, diags := flattenTriggersFramework(ctx, &raw)
	require.False(t, diags.HasError(), "%s", diags)
	var tm []triggerModel
	require.False(t, flat.ElementsAs(ctx, &tm, false).HasError())
	var sched []scheduleTriggerModel
	require.False(t, tm[0].ScheduleTrigger.ElementsAs(ctx, &sched, false).HasError())
	require.Len(t, sched, 1)
	assert.Equal(t, "09a6a844-f557-4b8b-a06a-18d9bf71244e", sched[0].JobID.ValueString())

	// No job id in the response (the write response of an older definition): null, not an error.
	delete(raw[0].(map[string]interface{})["schedule"].(map[string]interface{}), "jobId")
	flat, diags = flattenTriggersFramework(ctx, &raw)
	require.False(t, diags.HasError(), "%s", diags)
	require.False(t, flat.ElementsAs(ctx, &tm, false).HasError())
	require.False(t, tm[0].ScheduleTrigger.ElementsAs(ctx, &sched, false).HasError())
	assert.True(t, sched[0].JobID.IsNull())
}

// TestReleaseDefinitionTriggers_packageTrigger covers release-109: the package trigger round-trips.
func TestReleaseDefinitionTriggers_packageTrigger(t *testing.T) {
	ctx := context.Background()
	pkg := types.ListValueMust(types.ObjectType{AttrTypes: releaseDefinitionPackageTriggerAttrTypes}, []attr.Value{
		types.ObjectValueMust(releaseDefinitionPackageTriggerAttrTypes, map[string]attr.Value{"alias": types.StringValue("_feed")}),
	})
	trig := releaseDefinitionTriggerList(t, map[string]attr.Value{"package_trigger": pkg})

	raw, err := expandTriggersFramework(ctx, trig)
	require.NoError(t, err)
	require.Len(t, raw, 1)
	assert.Equal(t, map[string]interface{}{"triggerType": "package", "alias": "_feed"}, raw[0])

	flat, diags := flattenTriggersFramework(ctx, &raw)
	require.False(t, diags.HasError(), "%s", diags)
	var tm []triggerModel
	require.False(t, flat.ElementsAs(ctx, &tm, false).HasError())
	require.Len(t, tm, 1)
	var back []releaseDefinitionPackageTriggerModel
	require.False(t, tm[0].PackageTrigger.ElementsAs(ctx, &back, false).HasError())
	require.Len(t, back, 1)
	assert.Equal(t, "_feed", back[0].Alias.ValueString())
}

// TestReleaseDefinitionTriggers_pullRequestExtras covers release-106, 107 and 108: the status policy
// name and the explicit code repository reference are written and read back.
func TestReleaseDefinitionTriggers_pullRequestExtras(t *testing.T) {
	ctx := context.Background()
	repoRef := types.ObjectValueMust(releaseDefinitionCodeRepositoryReferenceAttrTypes, map[string]attr.Value{
		"system_type": types.StringValue("tfsGit"),
		"repository_reference": types.MapValueMust(types.StringType, map[string]attr.Value{
			"pullRequestProjectId":    types.StringValue("proj-1"),
			"pullRequestRepositoryId": types.StringValue("repo-1"),
		}),
	})
	pr := types.ObjectValueMust(pullRequestTriggerAttrTypes, map[string]attr.Value{
		"artifact_alias":            types.StringValue("_build"),
		"target_branches":           releaseDefinitionStringList("refs/heads/main"),
		"tags":                      releaseDefinitionStringList(),
		"use_artifact_reference":    types.BoolValue(false),
		"status_policy_name":        types.StringValue("release-pr-status"),
		"code_repository_reference": repoRef,
	})
	trig := releaseDefinitionTriggerList(t, map[string]attr.Value{
		"pull_request_trigger": types.ListValueMust(types.ObjectType{AttrTypes: pullRequestTriggerAttrTypes}, []attr.Value{pr}),
	})

	raw, err := expandTriggersFramework(ctx, trig)
	require.NoError(t, err)
	require.Len(t, raw, 1)
	entry := raw[0].(map[string]interface{})
	assert.Equal(t, "release-pr-status", entry["statusPolicyName"])
	config := entry["pullRequestConfiguration"].(map[string]interface{})
	assert.Equal(t, false, config["useArtifactReference"])
	assert.Equal(t, map[string]interface{}{
		"systemType": "tfsGit",
		"repositoryReference": map[string]interface{}{
			"pullRequestProjectId":    map[string]interface{}{"value": "proj-1"},
			"pullRequestRepositoryId": map[string]interface{}{"value": "repo-1"},
		},
	}, config["codeRepositoryReference"])

	flat, diags := flattenTriggersFramework(ctx, &raw)
	require.False(t, diags.HasError(), "%s", diags)
	var tm []triggerModel
	require.False(t, flat.ElementsAs(ctx, &tm, false).HasError())
	var prs []pullRequestTriggerModel
	require.False(t, tm[0].PullRequestTrigger.ElementsAs(ctx, &prs, false).HasError())
	require.Len(t, prs, 1)
	assert.Equal(t, "release-pr-status", prs[0].StatusPolicyName.ValueString())
	assert.True(t, prs[0].CodeRepositoryReference.Equal(repoRef), "code_repository_reference must round-trip: %s", prs[0].CodeRepositoryReference)
}

// TestReleaseDefinitionTriggers_pullRequestDefaultsFromArtifact: a trigger without an explicit
// repository is read back with system type none, an empty reference and a null status policy.
func TestReleaseDefinitionTriggers_pullRequestDefaultsFromArtifact(t *testing.T) {
	ctx := context.Background()
	raw := []interface{}{map[string]interface{}{
		"triggerType":   "pullRequest",
		"artifactAlias": "_build",
		"pullRequestConfiguration": map[string]interface{}{
			"useArtifactReference":    true,
			"codeRepositoryReference": map[string]interface{}{"repositoryReference": map[string]interface{}{}, "systemType": "none"},
		},
		"statusPolicyName":  nil,
		"triggerConditions": []interface{}{map[string]interface{}{"targetBranch": "refs/heads/main", "tags": []interface{}{}}},
	}}

	flat, diags := flattenTriggersFramework(ctx, &raw)
	require.False(t, diags.HasError(), "%s", diags)
	var tm []triggerModel
	require.False(t, flat.ElementsAs(ctx, &tm, false).HasError())
	var prs []pullRequestTriggerModel
	require.False(t, tm[0].PullRequestTrigger.ElementsAs(ctx, &prs, false).HasError())
	require.Len(t, prs, 1)
	assert.True(t, prs[0].StatusPolicyName.IsNull())
	var ref struct {
		SystemType          types.String `tfsdk:"system_type"`
		RepositoryReference types.Map    `tfsdk:"repository_reference"`
	}
	require.False(t, prs[0].CodeRepositoryReference.As(ctx, &ref, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "none", ref.SystemType.ValueString())
	assert.Empty(t, ref.RepositoryReference.Elements())
}
