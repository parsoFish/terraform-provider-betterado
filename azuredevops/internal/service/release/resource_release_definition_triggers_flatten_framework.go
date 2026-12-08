package release

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// flattenTriggersFramework converts the ADO polymorphic *[]interface{} into types.List
// (ListNestedAttribute of triggerModel). All trigger variants from the API are grouped
// into a single triggerModel list element (matches the typical ADO shape).
func flattenTriggersFramework(ctx context.Context, triggers *[]interface{}) (types.List, diag.Diagnostics) {
	_ = ctx
	elemType := types.ObjectType{AttrTypes: triggerAttrTypes}
	cdElemType := types.ObjectType{AttrTypes: cdArtifactTriggerAttrTypes}
	schElemType := types.ObjectType{AttrTypes: scheduleTriggerAttrTypes}
	srtElemType := types.ObjectType{AttrTypes: sourceRepoTriggerAttrTypes}
	ciElemType := types.ObjectType{AttrTypes: containerImageTriggerAttrTypes}
	prElemType := types.ObjectType{AttrTypes: pullRequestTriggerAttrTypes}
	tagFilterElemType := types.ObjectType{AttrTypes: tagFilterAttrTypes}

	if triggers == nil || len(*triggers) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	var diags diag.Diagnostics
	var cdObjs []attr.Value
	var schObjs []attr.Value
	var srtObjs []attr.Value
	var ciObjs []attr.Value
	var prObjs []attr.Value
	var pkgObjs []attr.Value

	for _, raw := range *triggers {
		data, err := json.Marshal(raw)
		if err != nil {
			continue
		}
		var trigMap map[string]interface{}
		if err := json.Unmarshal(data, &trigMap); err != nil {
			continue
		}
		trigType, _ := trigMap["triggerType"].(string)
		switch trigType {
		case "artifactSource":
			alias := ""
			if v, ok := trigMap["artifactAlias"].(string); ok {
				alias = v
			}
			var bfVals []attr.Value
			var tagVals []attr.Value
			useBuildBranch := false
			createOnTagging := false
			if conds, ok := trigMap["triggerConditions"].([]interface{}); ok {
				for i, c := range conds {
					if cm, ok := c.(map[string]interface{}); ok {
						if sb, ok := cm["sourceBranch"].(string); ok && sb != "" {
							bfVals = append(bfVals, types.StringValue(sb))
						}
						// Read extras from the first condition entry only.
						if i == 0 {
							if v, ok := cm["tags"].([]interface{}); ok {
								for _, t := range v {
									if s, ok := t.(string); ok {
										tagVals = append(tagVals, types.StringValue(s))
									}
								}
							}
							if v, ok := cm["useBuildDefinitionBranch"].(bool); ok {
								useBuildBranch = v
							}
							if v, ok := cm["createReleaseOnBuildTagging"].(bool); ok {
								createOnTagging = v
							}
						}
					}
				}
			}
			bfList, d := types.ListValue(types.StringType, bfVals)
			diags.Append(d...)
			condList := types.ListValueMust(types.ObjectType{AttrTypes: releaseDefinitionCdTriggerConditionAttrTypes}, []attr.Value{})
			if conds, ok := trigMap["triggerConditions"].([]interface{}); ok {
				var cd diag.Diagnostics
				condList, cd = releaseDefinitionFlattenCdTriggerConditions(conds)
				diags.Append(cd...)
			}

			// Build tag_filter list: one element if any tags, empty list otherwise.
			var tagFilterObjs []attr.Value
			if len(tagVals) > 0 {
				tagList, d2 := types.ListValue(types.StringType, tagVals)
				diags.Append(d2...)
				tfObj, d2 := types.ObjectValue(tagFilterAttrTypes, map[string]attr.Value{
					"tags": tagList,
				})
				diags.Append(d2...)
				tagFilterObjs = append(tagFilterObjs, tfObj)
			}
			tagFilterList, d := types.ListValue(tagFilterElemType, tagFilterObjs)
			diags.Append(d...)

			obj, d := types.ObjectValue(cdArtifactTriggerAttrTypes, map[string]attr.Value{
				"artifact_alias":                  types.StringValue(alias),
				"branch_filters":                  bfList,
				"tag_filter":                      tagFilterList,
				"use_build_definition_branch":     types.BoolValue(useBuildBranch),
				"create_release_on_build_tagging": types.BoolValue(createOnTagging),
				"trigger_conditions":              condList,
			})
			diags.Append(d...)
			cdObjs = append(cdObjs, obj)

		case "schedule":
			onlyChanges := false
			startHours := int64(0)
			startMinutes := int64(0)
			tzID := "UTC"
			daysToRelease := int64(0)
			jobID := types.StringNull()
			if sched, ok := trigMap["schedule"].(map[string]interface{}); ok {
				if v, ok := sched["scheduleOnlyWithChanges"].(bool); ok {
					onlyChanges = v
				}
				if v, ok := sched["startHours"].(float64); ok {
					startHours = int64(v)
				}
				if v, ok := sched["startMinutes"].(float64); ok {
					startMinutes = int64(v)
				}
				if v, ok := sched["timeZoneId"].(string); ok {
					tzID = v
				}
				if v, ok := sched["daysToRelease"].(float64); ok {
					daysToRelease = int64(v)
				}
				if v, ok := sched["jobId"].(string); ok && v != "" {
					jobID = types.StringValue(v)
				}
			}
			obj, d := types.ObjectValue(scheduleTriggerAttrTypes, map[string]attr.Value{
				"schedule_only_with_changes": types.BoolValue(onlyChanges),
				"start_hours":                types.Int64Value(startHours),
				"start_minutes":              types.Int64Value(startMinutes),
				"time_zone_id":               types.StringValue(tzID),
				"days_to_release":            types.Int64Value(daysToRelease),
				"job_id":                     jobID,
			})
			diags.Append(d...)
			schObjs = append(schObjs, obj)

		case "sourceRepo":
			alias := ""
			if v, ok := trigMap["alias"].(string); ok {
				alias = v
			}
			var bfVals []attr.Value
			if bfs, ok := trigMap["branchFilters"].([]interface{}); ok {
				for _, bf := range bfs {
					if s, ok := bf.(string); ok {
						bfVals = append(bfVals, types.StringValue(s))
					}
				}
			}
			bfList, d := types.ListValue(types.StringType, bfVals)
			diags.Append(d...)
			obj, d := types.ObjectValue(sourceRepoTriggerAttrTypes, map[string]attr.Value{
				"alias":          types.StringValue(alias),
				"branch_filters": bfList,
			})
			diags.Append(d...)
			srtObjs = append(srtObjs, obj)

		case "containerImage":
			alias := ""
			if v, ok := trigMap["alias"].(string); ok {
				alias = v
			}
			label := ""
			if tfs, ok := trigMap["tagFilters"].([]interface{}); ok && len(tfs) > 0 {
				if tf, ok := tfs[0].(map[string]interface{}); ok {
					label, _ = tf["pattern"].(string)
				}
			}
			obj, d := types.ObjectValue(containerImageTriggerAttrTypes, map[string]attr.Value{
				"artifact_alias": types.StringValue(alias),
				"label":          types.StringValue(label),
			})
			diags.Append(d...)
			ciObjs = append(ciObjs, obj)

		case "pullRequest":
			artifactAlias := ""
			if v, ok := trigMap["artifactAlias"].(string); ok {
				artifactAlias = v
			}
			var targetBranchVals []attr.Value
			var prTagVals []attr.Value
			if conds, ok := trigMap["triggerConditions"].([]interface{}); ok {
				for _, c := range conds {
					if cm, ok := c.(map[string]interface{}); ok {
						if tb, ok := cm["targetBranch"].(string); ok && tb != "" {
							targetBranchVals = append(targetBranchVals, types.StringValue(tb))
						}
						// Collect tags from the first condition that has them.
						if len(prTagVals) == 0 {
							if v, ok := cm["tags"].([]interface{}); ok {
								for _, t := range v {
									if s, ok := t.(string); ok {
										prTagVals = append(prTagVals, types.StringValue(s))
									}
								}
							}
						}
					}
				}
			}
			tbList, d := types.ListValue(types.StringType, targetBranchVals)
			diags.Append(d...)
			prTagList, d := types.ListValue(types.StringType, prTagVals)
			diags.Append(d...)
			useArtifactRef := true
			if pc, ok := trigMap["pullRequestConfiguration"].(map[string]interface{}); ok {
				if v, ok := pc["useArtifactReference"].(bool); ok {
					useArtifactRef = v
				}
			}
			statusPolicyName := types.StringNull()
			if v, ok := trigMap["statusPolicyName"].(string); ok && v != "" {
				statusPolicyName = types.StringValue(v)
			}
			var codeRepoRaw interface{}
			if pc, ok := trigMap["pullRequestConfiguration"].(map[string]interface{}); ok {
				codeRepoRaw = pc["codeRepositoryReference"]
			}
			codeRepo, cd := releaseDefinitionFlattenCodeRepositoryReference(codeRepoRaw)
			diags.Append(cd...)
			obj, d := types.ObjectValue(pullRequestTriggerAttrTypes, map[string]attr.Value{
				"artifact_alias":            types.StringValue(artifactAlias),
				"target_branches":           tbList,
				"tags":                      prTagList,
				"use_artifact_reference":    types.BoolValue(useArtifactRef),
				"status_policy_name":        statusPolicyName,
				"code_repository_reference": codeRepo,
			})
			diags.Append(d...)
			prObjs = append(prObjs, obj)

		case "package":
			alias, _ := trigMap["alias"].(string)
			obj, d := types.ObjectValue(releaseDefinitionPackageTriggerAttrTypes, map[string]attr.Value{
				"alias": types.StringValue(alias),
			})
			diags.Append(d...)
			pkgObjs = append(pkgObjs, obj)
		}
	}

	if len(cdObjs) == 0 && len(schObjs) == 0 && len(srtObjs) == 0 && len(ciObjs) == 0 && len(prObjs) == 0 && len(pkgObjs) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), diags
	}

	cdList, d := types.ListValue(cdElemType, cdObjs)
	diags.Append(d...)
	schList, d := types.ListValue(schElemType, schObjs)
	diags.Append(d...)
	srtList, d := types.ListValue(srtElemType, srtObjs)
	diags.Append(d...)
	ciList, d := types.ListValue(ciElemType, ciObjs)
	diags.Append(d...)
	prList, d := types.ListValue(prElemType, prObjs)
	diags.Append(d...)
	pkgList, d := types.ListValue(types.ObjectType{AttrTypes: releaseDefinitionPackageTriggerAttrTypes}, pkgObjs)
	diags.Append(d...)

	trigObj, d := types.ObjectValue(triggerAttrTypes, map[string]attr.Value{
		"cd_artifact_trigger":     cdList,
		"schedule_trigger":        schList,
		"source_repo_trigger":     srtList,
		"container_image_trigger": ciList,
		"pull_request_trigger":    prList,
		"package_trigger":         pkgList,
	})
	diags.Append(d...)

	list, d := types.ListValue(elemType, []attr.Value{trigObj})
	diags.Append(d...)
	return list, diags
}
