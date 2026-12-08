package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// -------------------------------------------------------------------------
// Triggers expand/flatten
// -------------------------------------------------------------------------

// expandTriggersFramework converts types.List (ListNestedAttribute of triggerModel) into
// []interface{} that ADO's polymorphic Triggers field accepts.
func expandTriggersFramework(ctx context.Context, list types.List) ([]interface{}, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var models []triggerModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding triggers: %s", d)
	}
	result := make([]interface{}, 0)
	for _, t := range models {
		// CD artifact triggers
		if !t.CdArtifactTrigger.IsNull() && !t.CdArtifactTrigger.IsUnknown() {
			var cdModels []cdArtifactTriggerModel
			if d := t.CdArtifactTrigger.ElementsAs(ctx, &cdModels, false); d.HasError() {
				return nil, fmt.Errorf("decoding cd_artifact_trigger: %s", d)
			}
			for _, cd := range cdModels {
				trigEntry := map[string]interface{}{
					"triggerType":   "artifactSource",
					"artifactAlias": cd.ArtifactAlias.ValueString(),
				}
				trigEntry["triggerConditions"] = expandCdArtifactTriggerConditionsFramework(ctx, cd)
				result = append(result, trigEntry)
			}
		}
		// Schedule triggers
		if !t.ScheduleTrigger.IsNull() && !t.ScheduleTrigger.IsUnknown() {
			var schModels []scheduleTriggerModel
			if d := t.ScheduleTrigger.ElementsAs(ctx, &schModels, false); d.HasError() {
				return nil, fmt.Errorf("decoding schedule_trigger: %s", d)
			}
			for _, sch := range schModels {
				schedule := map[string]interface{}{
					"scheduleOnlyWithChanges": sch.ScheduleOnlyWithChanges.ValueBool(),
					"startHours":              int(sch.StartHours.ValueInt64()),
					"startMinutes":            int(sch.StartMinutes.ValueInt64()),
					"timeZoneId":              sch.TimeZoneID.ValueString(),
					"daysToRelease":           int(sch.DaysToRelease.ValueInt64()),
				}
				result = append(result, map[string]interface{}{
					"triggerType": "schedule",
					"schedule":    schedule,
				})
			}
		}
		// Source repo triggers
		if !t.SourceRepoTrigger.IsNull() && !t.SourceRepoTrigger.IsUnknown() {
			var srtModels []sourceRepoTriggerModel
			if d := t.SourceRepoTrigger.ElementsAs(ctx, &srtModels, false); d.HasError() {
				return nil, fmt.Errorf("decoding source_repo_trigger: %s", d)
			}
			for _, srt := range srtModels {
				trigEntry := map[string]interface{}{
					"triggerType": "sourceRepo",
					"alias":       srt.Alias.ValueString(),
				}
				if !srt.BranchFilters.IsNull() && !srt.BranchFilters.IsUnknown() {
					var bfs []string
					if d := srt.BranchFilters.ElementsAs(ctx, &bfs, false); d.HasError() {
						return nil, fmt.Errorf("decoding source_repo_trigger branch_filters: %s", d)
					}
					if len(bfs) > 0 {
						trigEntry["branchFilters"] = bfs
					}
				}
				result = append(result, trigEntry)
			}
		}
		// Container image triggers
		if !t.ContainerImageTrigger.IsNull() && !t.ContainerImageTrigger.IsUnknown() {
			var ciModels []containerImageTriggerModel
			if d := t.ContainerImageTrigger.ElementsAs(ctx, &ciModels, false); d.HasError() {
				return nil, fmt.Errorf("decoding container_image_trigger: %s", d)
			}
			for _, ci := range ciModels {
				trigEntry := map[string]interface{}{
					"triggerType": "containerImage",
					"alias":       ci.ArtifactAlias.ValueString(),
				}
				if label := ci.Label.ValueString(); label != "" {
					trigEntry["tagFilters"] = []interface{}{
						map[string]interface{}{"pattern": label},
					}
				}
				result = append(result, trigEntry)
			}
		}
		// Pull request triggers
		if !t.PullRequestTrigger.IsNull() && !t.PullRequestTrigger.IsUnknown() {
			var prModels []pullRequestTriggerModel
			if d := t.PullRequestTrigger.ElementsAs(ctx, &prModels, false); d.HasError() {
				return nil, fmt.Errorf("decoding pull_request_trigger: %s", d)
			}
			for _, pr := range prModels {
				trigEntry := map[string]interface{}{
					"triggerType":   "pullRequest",
					"artifactAlias": pr.ArtifactAlias.ValueString(),
				}
				// Each (target_branch, tags) combination maps to one PullRequestFilter condition.
				// We build a single condition per trigger entry carrying both target_branches and tags.
				var targetBranches []string
				if !pr.TargetBranches.IsNull() && !pr.TargetBranches.IsUnknown() {
					if d := pr.TargetBranches.ElementsAs(ctx, &targetBranches, false); d.HasError() {
						return nil, fmt.Errorf("decoding pull_request_trigger target_branches: %s", d)
					}
				}
				var prTags []string
				if !pr.Tags.IsNull() && !pr.Tags.IsUnknown() {
					if d := pr.Tags.ElementsAs(ctx, &prTags, false); d.HasError() {
						return nil, fmt.Errorf("decoding pull_request_trigger tags: %s", d)
					}
				}
				if len(targetBranches) > 0 || len(prTags) > 0 {
					conditions := make([]map[string]interface{}, 0)
					for _, tb := range targetBranches {
						cond := map[string]interface{}{"targetBranch": tb}
						if len(prTags) > 0 {
							cond["tags"] = prTags
						}
						conditions = append(conditions, cond)
					}
					if len(conditions) == 0 && len(prTags) > 0 {
						// tags without target_branches: emit one condition with empty targetBranch
						conditions = append(conditions, map[string]interface{}{
							"targetBranch": "",
							"tags":         prTags,
						})
					}
					trigEntry["triggerConditions"] = conditions
				}
				// ADO requires a non-null repository reference for a pull request
				// trigger. For source-based (Build) artifacts, useArtifactReference
				// tells ADO to derive it from the linked artifact.
				useArtifactRef := true
				if !pr.UseArtifactReference.IsNull() && !pr.UseArtifactReference.IsUnknown() {
					useArtifactRef = pr.UseArtifactReference.ValueBool()
				}
				prConfig := map[string]interface{}{
					"useArtifactReference": useArtifactRef,
				}
				if err := releaseDefinitionExpandPullRequestExtras(ctx, pr, trigEntry, prConfig); err != nil {
					return nil, err
				}
				trigEntry["pullRequestConfiguration"] = prConfig
				result = append(result, trigEntry)
			}
		}
		// Package triggers
		packageTriggers, err := releaseDefinitionExpandPackageTriggers(ctx, t.PackageTrigger)
		if err != nil {
			return nil, err
		}
		result = append(result, packageTriggers...)
	}
	return result, nil
}

// expandCdArtifactTriggerConditionsFramework builds the triggerConditions slice for a
// cd_artifact_trigger, incorporating branch_filters, tag_filter, use_build_definition_branch,
// and create_release_on_build_tagging. Keeps the trigger conditions provider 2.0.2 built.
func expandCdArtifactTriggerConditionsFramework(ctx context.Context, cd cdArtifactTriggerModel) []map[string]interface{} {
	if explicit, ok := releaseDefinitionExpandCdTriggerConditions(ctx, cd.TriggerConditions); ok {
		return explicit
	}
	var conditions []map[string]interface{}
	if !cd.BranchFilters.IsNull() && !cd.BranchFilters.IsUnknown() {
		var bfs []string
		if d := cd.BranchFilters.ElementsAs(ctx, &bfs, false); !d.HasError() {
			for _, bf := range bfs {
				conditions = append(conditions, map[string]interface{}{"sourceBranch": bf})
			}
		}
	}

	// Gather tag_filter tags, use_build_definition_branch, create_release_on_build_tagging.
	var tags []string
	if !cd.TagFilter.IsNull() && !cd.TagFilter.IsUnknown() {
		var tfModels []tagFilterModel
		if d := cd.TagFilter.ElementsAs(ctx, &tfModels, false); !d.HasError() && len(tfModels) > 0 {
			tf := tfModels[0]
			if !tf.Tags.IsNull() && !tf.Tags.IsUnknown() {
				_ = tf.Tags.ElementsAs(ctx, &tags, false)
			}
		}
	}
	useBuildBranch := cd.UseBuildDefinitionBranch.ValueBool()
	createOnTagging := cd.CreateReleaseOnBuildTagging.ValueBool()

	hasExtras := len(tags) > 0 || useBuildBranch || createOnTagging
	if !hasExtras {
		return conditions
	}

	// The extras are trigger-wide, so every branch condition carries them. If no
	// branch conditions exist, create a synthetic entry with empty sourceBranch as
	// the container.
	if len(conditions) == 0 {
		conditions = []map[string]interface{}{{"sourceBranch": ""}}
	}
	for _, condition := range conditions {
		if len(tags) > 0 {
			condition["tags"] = tags
		}
		if useBuildBranch {
			condition["useBuildDefinitionBranch"] = true
		}
		if createOnTagging {
			condition["createReleaseOnBuildTagging"] = true
		}
	}
	return conditions
}
