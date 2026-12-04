package build

// resource_build_definition_framework_read.go — API -> model (Read / flatten) for
// betterado_build_definition.

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// ── Private helpers ──────────────────────────────────────────────────────────

// readIntoModel fetches the build definition from ADO and populates model fields.
// removeResource is called when the resource no longer exists (404).
func (r *BuildDefinitionResource) readIntoModel(
	ctx context.Context,
	defIDStr, projectID string,
	model *buildDefinitionModel,
	removeResource func(context.Context),
) error {
	defID, err := strconv.Atoi(defIDStr)
	if err != nil {
		return fmt.Errorf("invalid build definition ID %q: %w", defIDStr, err)
	}

	def, apiErr := r.client.BuildClient.GetDefinition(r.client.Ctx, build.GetDefinitionArgs{
		Project:      &projectID,
		DefinitionId: &defID,
	})
	if apiErr != nil {
		if utils.ResponseWasNotFound(apiErr) {
			removeResource(r.client.Ctx)
			return nil
		}
		return fmt.Errorf("reading build definition (id: %s): %w", defIDStr, apiErr)
	}

	model.ID = types.StringValue(strconv.Itoa(*def.Id))
	if def.Name != nil {
		model.Name = types.StringValue(*def.Name)
	}
	model.ProjectID = types.StringValue(projectID)

	if def.Path != nil {
		model.Path = types.StringValue(*def.Path)
	}

	if def.Revision != nil {
		model.Revision = types.Int64Value(int64(*def.Revision))
	}

	if def.Queue != nil && def.Queue.Pool != nil && def.Queue.Pool.Name != nil {
		model.AgentPoolName = types.StringValue(*def.Queue.Pool.Name)
	}

	if def.JobAuthorizationScope != nil {
		model.JobAuthorizationScope = types.StringValue(string(*def.JobAuthorizationScope))
	}

	if def.QueueStatus != nil {
		model.QueueStatus = types.StringValue(string(*def.QueueStatus))
	}

	// Read repository fields back.
	if def.Repository != nil {
		repo := def.Repository
		repoModel := buildDefinitionRepositoryModel{}
		if repo.Id != nil {
			repoModel.RepoID = types.StringValue(*repo.Id)
		} else {
			repoModel.RepoID = types.StringValue("")
		}
		if repo.Type != nil {
			repoModel.RepoType = types.StringValue(*repo.Type)
		} else {
			repoModel.RepoType = types.StringValue("")
		}
		if repo.DefaultBranch != nil {
			repoModel.BranchName = types.StringValue(*repo.DefaultBranch)
		} else {
			repoModel.BranchName = types.StringValue("")
		}
		if repo.Url != nil {
			repoModel.URL = types.StringValue(*repo.Url)
		} else {
			repoModel.URL = types.StringValue("")
		}
		// Properties: connectedServiceId, reportBuildStatus.
		if repo.Properties != nil {
			props := *repo.Properties
			if sc, ok := props["connectedServiceId"]; ok {
				repoModel.ServiceConnectionID = types.StringValue(sc)
			} else {
				repoModel.ServiceConnectionID = types.StringValue("")
			}
			if rbs, ok := props["reportBuildStatus"]; ok {
				repoModel.ReportBuildStatus = types.BoolValue(rbs == "true")
			} else {
				repoModel.ReportBuildStatus = types.BoolValue(true)
			}
		} else {
			repoModel.ServiceConnectionID = types.StringValue("")
			repoModel.ReportBuildStatus = types.BoolValue(true)
		}
		// YmlPath from process.
		if def.Process != nil {
			if yamlProc, ok := def.Process.(*build.YamlProcess); ok && yamlProc.YamlFilename != nil {
				repoModel.YmlPath = types.StringValue(*yamlProc.YamlFilename)
			} else {
				repoModel.YmlPath = types.StringValue("")
			}
		} else {
			repoModel.YmlPath = types.StringValue("")
		}
		// github_enterprise_url: not returned by API — preserve from state.
		if !model.Repository.IsNull() && !model.Repository.IsUnknown() {
			var existingRepos []buildDefinitionRepositoryModel
			if diags := model.Repository.ElementsAs(ctx, &existingRepos, false); !diags.HasError() && len(existingRepos) > 0 {
				repoModel.GithubEnterpriseURL = existingRepos[0].GithubEnterpriseURL
			} else {
				repoModel.GithubEnterpriseURL = types.StringValue("")
			}
		} else {
			repoModel.GithubEnterpriseURL = types.StringValue("")
		}

		// Build the list value.
		repoObjType := types.ObjectType{
			AttrTypes: map[string]attr.Type{
				"yml_path":              types.StringType,
				"repo_id":               types.StringType,
				"repo_type":             types.StringType,
				"branch_name":           types.StringType,
				"service_connection_id": types.StringType,
				"github_enterprise_url": types.StringType,
				"url":                   types.StringType,
				"report_build_status":   types.BoolType,
			},
		}
		repoListVal, diags := types.ListValueFrom(ctx, repoObjType, []buildDefinitionRepositoryModel{repoModel})
		if diags.HasError() {
			return fmt.Errorf("converting repository to list value")
		}
		model.Repository = repoListVal
	}

	// Read variable fields back.
	if def.Variables != nil && len(*def.Variables) > 0 {
		// Build a map from existing state for secret_value (API never returns secret values).
		existingSecrets := map[string]string{}
		if !model.Variable.IsNull() && !model.Variable.IsUnknown() {
			var existingVars []buildDefinitionVariableModel
			if diags := model.Variable.ElementsAs(ctx, &existingVars, false); !diags.HasError() {
				for _, ev := range existingVars {
					existingSecrets[ev.Name.ValueString()] = ev.SecretValue.ValueString()
				}
			}
		}
		vars := make([]buildDefinitionVariableModel, 0, len(*def.Variables))
		for name, v := range *def.Variables {
			vm := buildDefinitionVariableModel{
				Name:          types.StringValue(name),
				IsSecret:      types.BoolValue(v.IsSecret != nil && *v.IsSecret),
				AllowOverride: types.BoolValue(v.AllowOverride == nil || *v.AllowOverride),
			}
			if v.IsSecret != nil && *v.IsSecret {
				// Secret: API returns empty value; preserve from state.
				vm.Value = types.StringValue("")
				if sv, ok := existingSecrets[name]; ok {
					vm.SecretValue = types.StringValue(sv)
				} else {
					vm.SecretValue = types.StringValue("")
				}
			} else {
				if v.Value != nil {
					vm.Value = types.StringValue(*v.Value)
				} else {
					vm.Value = types.StringValue("")
				}
				vm.SecretValue = types.StringValue("")
			}
			vars = append(vars, vm)
		}
		varObjType := types.ObjectType{
			AttrTypes: map[string]attr.Type{
				"name":           types.StringType,
				"value":          types.StringType,
				"secret_value":   types.StringType,
				"is_secret":      types.BoolType,
				"allow_override": types.BoolType,
			},
		}
		varSetVal, diags := types.SetValueFrom(ctx, varObjType, vars)
		if diags.HasError() {
			return fmt.Errorf("converting variables to set value")
		}
		model.Variable = varSetVal
	}
	// If API returns no variables but we had some, leave model.Variable as-is from plan
	// (empty set from defaults will be used).

	// agent_specification and skip_first_run: ADO doesn't reliably echo these back
	// on read, so we preserve the values already in the model (from plan/state).

	// AC1: Parse def.Triggers back into model.CITrigger / model.PullRequestTrigger
	// so that ADO-side trigger changes surface as drift on terraform plan.
	if def.Triggers != nil {
		if err := r.flattenTriggersIntoModel(ctx, *def.Triggers, model); err != nil {
			return fmt.Errorf("parsing triggers from API response: %w", err)
		}
	}

	return nil
}

// flattenTriggersIntoModel parses the raw API trigger list ([]interface{} where each
// element is a map[string]interface{}) back into model.CITrigger and
// model.PullRequestTrigger, mirroring the SDKv2
// flattenBuildDefinitionContinuousIntegrationTrigger /
// flattenBuildDefinitionPullRequestTrigger logic.
func (r *BuildDefinitionResource) flattenTriggersIntoModel(ctx context.Context, triggers []interface{}, model *buildDefinitionModel) error {
	// Shared attr type maps.
	filterObjType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"include": types.ListType{ElemType: types.StringType},
			"exclude": types.ListType{ElemType: types.StringType},
		},
	}
	filterListType := types.ListType{ElemType: filterObjType}

	ciOverrideObjType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"batch":                            types.BoolType,
			"max_concurrent_builds_per_branch": types.Int64Type,
			"polling_interval":                 types.Int64Type,
			"polling_job_id":                   types.StringType,
			"branch_filter":                    filterListType,
			"path_filter":                      filterListType,
		},
	}
	ciObjType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"use_yaml": types.BoolType,
			"override": types.ListType{ElemType: ciOverrideObjType},
		},
	}
	prOverrideObjType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"auto_cancel":   types.BoolType,
			"branch_filter": filterListType,
			"path_filter":   filterListType,
		},
	}
	forksObjType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"enabled":       types.BoolType,
			"share_secrets": types.BoolType,
		},
	}
	prObjType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"use_yaml":         types.BoolType,
			"initial_branch":   types.StringType,
			"comment_required": types.StringType,
			"override":         types.ListType{ElemType: prOverrideObjType},
			"forks":            types.ListType{ElemType: forksObjType},
		},
	}

	var ciTriggers []buildDefinitionCITriggerModel
	var prTriggers []buildDefinitionPRTriggerModel

	for _, raw := range triggers {
		ms, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		triggerType, _ := ms["triggerType"].(string)

		isYaml := false
		if sst, ok := ms["settingsSourceType"]; ok {
			switch v := sst.(type) {
			case float64:
				isYaml = int(v) == 2
			case int:
				isYaml = v == 2
			}
		}

		switch {
		case strings.EqualFold(triggerType, string(build.DefinitionTriggerTypeValues.ContinuousIntegration)):
			ct := buildDefinitionCITriggerModel{
				UseYAML: types.BoolValue(isYaml),
			}
			if !isYaml {
				// Build override sub-block.
				batchVal, _ := ms["batchChanges"].(bool)
				var maxConc int64
				if mc, ok := ms["maxConcurrentBuildsPerBranch"]; ok {
					switch v := mc.(type) {
					case float64:
						maxConc = int64(v)
					case int:
						maxConc = int64(v)
					}
				}
				var pollingInterval int64
				var pollingIntervalKnown bool
				if pi, ok := ms["pollingInterval"]; ok && pi != nil {
					switch v := pi.(type) {
					case float64:
						pollingInterval = int64(v)
						pollingIntervalKnown = true
					case int:
						pollingInterval = int64(v)
						pollingIntervalKnown = true
					}
				}
				pollingJobID := ""
				if pj, ok := ms["pollingJobId"]; ok && pj != nil {
					if s, ok := pj.(string); ok {
						pollingJobID = s
					}
				}

				branchFilterList, err := bdFwFlattenFilters(ctx, ms["branchFilters"], filterObjType, filterListType)
				if err != nil {
					return fmt.Errorf("ci_trigger branch_filter: %w", err)
				}
				pathFilterList, err := bdFwFlattenFilters(ctx, ms["pathFilters"], filterObjType, filterListType)
				if err != nil {
					return fmt.Errorf("ci_trigger path_filter: %w", err)
				}

				ovModel := buildDefinitionCIOverrideModel{
					Batch:                        types.BoolValue(batchVal),
					MaxConcurrentBuildsPerBranch: types.Int64Value(maxConc),
					BranchFilter:                 branchFilterList,
					PathFilter:                   pathFilterList,
					PollingJobID:                 types.StringValue(pollingJobID),
				}
				if pollingIntervalKnown {
					ovModel.PollingInterval = types.Int64Value(pollingInterval)
				} else {
					ovModel.PollingInterval = types.Int64Null()
				}

				overrideListVal, diags := types.ListValueFrom(ctx, ciOverrideObjType, []buildDefinitionCIOverrideModel{ovModel})
				if diags.HasError() {
					return fmt.Errorf("ci_trigger override list: diags error")
				}
				ct.Override = overrideListVal
			} else {
				ct.Override = types.ListValueMust(ciOverrideObjType, []attr.Value{})
			}
			ciTriggers = append(ciTriggers, ct)

		case strings.EqualFold(triggerType, string(build.DefinitionTriggerTypeValues.PullRequest)):
			pt := buildDefinitionPRTriggerModel{}
			pt.UseYAML = types.BoolValue(isYaml)

			// initial_branch: first branch filter entry (strip leading "+").
			initialBranch := "Managed by Terraform"
			if bfs, ok := ms["branchFilters"]; ok {
				if bfSlice, ok := bfs.([]interface{}); ok && len(bfSlice) > 0 {
					if s, ok := bfSlice[0].(string); ok {
						initialBranch = strings.TrimPrefix(s, "+")
					}
				}
			}
			pt.InitialBranch = types.StringValue(initialBranch)

			// comment_required.
			commentRequired := ""
			isCommentReq, _ := ms["isCommentRequiredForPullRequest"].(bool)
			isCommentReqNonTeam, _ := ms["requireCommentsForNonTeamMembersOnly"].(bool)
			if isCommentReq {
				commentRequired = "All"
			}
			if isCommentReq && isCommentReqNonTeam {
				commentRequired = "NonTeamMembers"
			}
			// Try requireCommentsStrategy (newer API field).
			if rcs, ok := ms["requireCommentsStrategy"]; ok && rcs != nil {
				if s, ok := rcs.(string); ok && s != "" {
					commentRequired = s
				}
			}
			pt.CommentRequired = types.StringValue(commentRequired)

			// forks.
			forksEnabled := false
			shareSecrets := false
			if forks, ok := ms["forks"]; ok {
				if forkMap, ok := forks.(map[string]interface{}); ok {
					forksEnabled, _ = forkMap["enabled"].(bool)
					shareSecrets, _ = forkMap["allowSecrets"].(bool)
				}
			}
			forksModel := buildDefinitionForksModel{
				Enabled:      types.BoolValue(forksEnabled),
				ShareSecrets: types.BoolValue(shareSecrets),
			}
			forksListVal, diags := types.ListValueFrom(ctx, forksObjType, []buildDefinitionForksModel{forksModel})
			if diags.HasError() {
				return fmt.Errorf("pull_request_trigger forks list: diags error")
			}
			pt.Forks = forksListVal

			// override (only when not use_yaml).
			if !isYaml {
				autoCancel := true
				if ac, ok := ms["autoCancel"]; ok {
					autoCancel, _ = ac.(bool)
				}
				branchFilterList, err := bdFwFlattenFilters(ctx, ms["branchFilters"], filterObjType, filterListType)
				if err != nil {
					return fmt.Errorf("pull_request_trigger branch_filter: %w", err)
				}
				pathFilterList, err := bdFwFlattenFilters(ctx, ms["pathFilters"], filterObjType, filterListType)
				if err != nil {
					return fmt.Errorf("pull_request_trigger path_filter: %w", err)
				}
				ovModel := buildDefinitionPROverrideModel{
					AutoCancel:   types.BoolValue(autoCancel),
					BranchFilter: branchFilterList,
					PathFilter:   pathFilterList,
				}
				overrideListVal, diags := types.ListValueFrom(ctx, prOverrideObjType, []buildDefinitionPROverrideModel{ovModel})
				if diags.HasError() {
					return fmt.Errorf("pull_request_trigger override list: diags error")
				}
				pt.Override = overrideListVal
			} else {
				pt.Override = types.ListValueMust(prOverrideObjType, []attr.Value{})
			}

			prTriggers = append(prTriggers, pt)
		}
	}

	// Write CI trigger back to model if found in API response.
	if len(ciTriggers) > 0 {
		ciListVal, diags := types.ListValueFrom(ctx, ciObjType, ciTriggers)
		if diags.HasError() {
			return fmt.Errorf("ci_trigger list value: diags error")
		}
		model.CITrigger = ciListVal
	} else if !model.CITrigger.IsNull() {
		// API returned no CI trigger — clear model to surface drift.
		model.CITrigger = types.ListValueMust(ciObjType, []attr.Value{})
	}

	// Write PR trigger back to model if found in API response.
	if len(prTriggers) > 0 {
		prListVal, diags := types.ListValueFrom(ctx, prObjType, prTriggers)
		if diags.HasError() {
			return fmt.Errorf("pull_request_trigger list value: diags error")
		}
		model.PullRequestTrigger = prListVal
	} else if !model.PullRequestTrigger.IsNull() {
		// API returned no PR trigger — clear model to surface drift.
		model.PullRequestTrigger = types.ListValueMust(prObjType, []attr.Value{})
	}

	return nil
}

// bdFwFlattenFilters converts an API branch/path filter slice ([]string with "+"/"-" prefix)
// into a types.List of filterModel objects.
func bdFwFlattenFilters(ctx context.Context, raw interface{}, filterObjType types.ObjectType, filterListType types.ListType) (types.List, error) {
	emptyList := types.ListValueMust(filterObjType, []attr.Value{})
	if raw == nil {
		return emptyList, nil
	}
	rawSlice, ok := raw.([]interface{})
	if !ok || len(rawSlice) == 0 {
		return emptyList, nil
	}

	var include []string
	var exclude []string
	for _, v := range rawSlice {
		s, ok := v.(string)
		if !ok {
			continue
		}
		if strings.HasPrefix(s, "-") {
			exclude = append(exclude, strings.TrimPrefix(s, "-"))
		} else {
			include = append(include, strings.TrimPrefix(s, "+"))
		}
	}

	inclListVal, diags := types.ListValueFrom(ctx, types.StringType, include)
	if diags.HasError() {
		return emptyList, fmt.Errorf("include filter list")
	}
	exclListVal, diags := types.ListValueFrom(ctx, types.StringType, exclude)
	if diags.HasError() {
		return emptyList, fmt.Errorf("exclude filter list")
	}

	fm := buildDefinitionFilterModel{
		Include: inclListVal,
		Exclude: exclListVal,
	}
	listVal, diags := types.ListValueFrom(ctx, filterObjType, []buildDefinitionFilterModel{fm})
	if diags.HasError() {
		return emptyList, fmt.Errorf("filter model list")
	}
	_ = filterListType
	return listVal, nil
}
