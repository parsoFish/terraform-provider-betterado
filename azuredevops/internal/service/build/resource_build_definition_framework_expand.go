package build

// resource_build_definition_framework_expand.go — model -> API (Create / Update expand)
// for betterado_build_definition.

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// expandBuildDefinitionFw converts the model to an ADO BuildDefinition struct.
func (r *BuildDefinitionResource) expandBuildDefinitionFw(ctx context.Context, model buildDefinitionModel, idStr string) (*build.BuildDefinition, error) {
	projectID := model.ProjectID.ValueString()

	// Parse repository.
	var repos []buildDefinitionRepositoryModel
	if !model.Repository.IsNull() && !model.Repository.IsUnknown() {
		diags := model.Repository.ElementsAs(ctx, &repos, false)
		if diags.HasError() {
			return nil, fmt.Errorf("expanding repository attributes")
		}
	}
	if len(repos) != 1 {
		return nil, fmt.Errorf("exactly one repository block is required; got %d", len(repos))
	}
	repo := repos[0]

	repoID := repo.RepoID.ValueString()
	repoType := repo.RepoType.ValueString()
	repoURL := repo.URL.ValueString()
	branchName := repo.BranchName.ValueString()
	ymlPath := repo.YmlPath.ValueString()
	serviceConnID := repo.ServiceConnectionID.ValueString()
	reportStatus := repo.ReportBuildStatus.ValueBool()
	gheURL := repo.GithubEnterpriseURL.ValueString()

	if repoType == "GitHub" && repoURL == "" {
		repoURL = fmt.Sprintf("https://github.com/%s.git", repoID)
	}
	if gheURL != "" {
		repoURL = gheURL
	}

	// Compute reference ID for updates.
	var defIDRef *int
	if idStr != "" {
		n, err := strconv.Atoi(idStr)
		if err == nil {
			defIDRef = &n
		}
	}

	revision := int(model.Revision.ValueInt64())

	queueStatusStr := model.QueueStatus.ValueString()
	if queueStatusStr == "" {
		queueStatusStr = "enabled"
	}
	queueStatus := build.DefinitionQueueStatus(queueStatusStr)

	def := build.BuildDefinition{
		Id:       defIDRef,
		Name:     converter.String(model.Name.ValueString()),
		Path:     converter.String(model.Path.ValueString()),
		Revision: converter.Int(revision),
		Repository: &build.BuildRepository{
			Url:           &repoURL,
			Id:            &repoID,
			Name:          &repoID,
			DefaultBranch: &branchName,
			Type:          &repoType,
			Properties: &map[string]string{
				"connectedServiceId": serviceConnID,
				"reportBuildStatus":  strconv.FormatBool(reportStatus),
			},
		},
		Process: &build.YamlProcess{
			YamlFilename: &ymlPath,
		},
		QueueStatus: &queueStatus,
		Type:        &build.DefinitionTypeValues.Build,
		Quality:     &build.DefinitionQualityValues.Definition,
	}

	if agentPool := model.AgentPoolName.ValueString(); agentPool != "" {
		def.Queue = &build.AgentPoolQueue{
			Name: &agentPool,
			Pool: &build.TaskAgentPoolReference{
				Name: &agentPool,
			},
		}
	}

	if scope := model.JobAuthorizationScope.ValueString(); scope != "" {
		s := build.BuildAuthorizationScope(scope)
		def.JobAuthorizationScope = &s
	}

	// agent_specification: only relevant for OtherGit/jobs-based pipelines (deferred subtree).
	// For YAML pipelines it is stored inside the Process/target map. Since jobs are
	// deliberately deferred in this framework implementation, agent_specification is
	// accepted in schema (for future use) but not wired to the API object here.
	// See docs/build-gap-matrix.md for the NOT-migrated note.

	// Wire variables.
	if !model.Variable.IsNull() && !model.Variable.IsUnknown() {
		var vars []buildDefinitionVariableModel
		if diags := model.Variable.ElementsAs(ctx, &vars, false); !diags.HasError() && len(vars) > 0 {
			varMap := make(map[string]build.BuildDefinitionVariable, len(vars))
			for _, v := range vars {
				name := v.Name.ValueString()
				isSecret := v.IsSecret.ValueBool()
				allowOverride := v.AllowOverride.ValueBool()
				bdv := build.BuildDefinitionVariable{
					IsSecret:      &isSecret,
					AllowOverride: &allowOverride,
				}
				if isSecret {
					sv := v.SecretValue.ValueString()
					bdv.Value = &sv
				} else {
					val := v.Value.ValueString()
					bdv.Value = &val
				}
				varMap[name] = bdv
			}
			def.Variables = &varMap
		}
	}

	// Wire ci_trigger.
	var allTriggers []interface{}
	if !model.CITrigger.IsNull() && !model.CITrigger.IsUnknown() {
		var ciTriggers []buildDefinitionCITriggerModel
		if diags := model.CITrigger.ElementsAs(ctx, &ciTriggers, false); !diags.HasError() && len(ciTriggers) > 0 {
			ct := ciTriggers[0]
			switch {
			case ct.UseYAML.ValueBool():
				allTriggers = append(allTriggers, map[string]interface{}{
					"triggerType":        "continuousIntegration",
					"settingsSourceType": 2,
				})
			case !ct.Override.IsNull() && !ct.Override.IsUnknown():
				var overrides []buildDefinitionCIOverrideModel
				if diags2 := ct.Override.ElementsAs(ctx, &overrides, false); !diags2.HasError() && len(overrides) > 0 {
					ov := overrides[0]
					trigger := map[string]interface{}{
						"triggerType":                  "continuousIntegration",
						"batchChanges":                 ov.Batch.ValueBool(),
						"maxConcurrentBuildsPerBranch": int(ov.MaxConcurrentBuildsPerBranch.ValueInt64()),
						"branchFilters":                expandBdFwFilters(ctx, ov.BranchFilter),
						"pathFilters":                  expandBdFwFilters(ctx, ov.PathFilter),
					}
					if !ov.PollingInterval.IsNull() && !ov.PollingInterval.IsUnknown() {
						trigger["pollingInterval"] = int(ov.PollingInterval.ValueInt64())
					}
					allTriggers = append(allTriggers, trigger)
				}
			default:
				// Bare ci_trigger block (no override, no use_yaml) — use_yaml defaults false.
				allTriggers = append(allTriggers, map[string]interface{}{
					"triggerType":        "continuousIntegration",
					"settingsSourceType": 1,
				})
			}
		}
	}

	// Wire pull_request_trigger.
	if !model.PullRequestTrigger.IsNull() && !model.PullRequestTrigger.IsUnknown() {
		var prTriggers []buildDefinitionPRTriggerModel
		if diags := model.PullRequestTrigger.ElementsAs(ctx, &prTriggers, false); !diags.HasError() && len(prTriggers) > 0 {
			pt := prTriggers[0]
			trigger := map[string]interface{}{
				"triggerType": "pullRequest",
				"autoCancel":  true,
			}
			if pt.UseYAML.ValueBool() {
				trigger["settingsSourceType"] = 2
			} else {
				trigger["settingsSourceType"] = 1
			}
			if cr := pt.CommentRequired.ValueString(); cr != "" {
				trigger["requireCommentsStrategy"] = cr
			}
			// Forks (Required in SDKv2 parity).
			if !pt.Forks.IsNull() && !pt.Forks.IsUnknown() {
				var forks []buildDefinitionForksModel
				if diags2 := pt.Forks.ElementsAs(ctx, &forks, false); !diags2.HasError() && len(forks) > 0 {
					f := forks[0]
					trigger["forks"] = map[string]interface{}{
						"enabled":      f.Enabled.ValueBool(),
						"allowSecrets": f.ShareSecrets.ValueBool(),
					}
				}
			}
			// Override.
			if !pt.Override.IsNull() && !pt.Override.IsUnknown() {
				var overrides []buildDefinitionPROverrideModel
				if diags2 := pt.Override.ElementsAs(ctx, &overrides, false); !diags2.HasError() && len(overrides) > 0 {
					ov := overrides[0]
					trigger["autoCancel"] = ov.AutoCancel.ValueBool()
					trigger["branchFilters"] = expandBdFwFilters(ctx, ov.BranchFilter)
					trigger["pathFilters"] = expandBdFwFilters(ctx, ov.PathFilter)
				}
			}
			allTriggers = append(allTriggers, trigger)
		}
	}

	if len(allTriggers) > 0 {
		def.Triggers = &allTriggers
	}

	_ = projectID // captured in caller
	return &def, nil
}

// expandBdFwFilters converts a list of filter models to ADO branch/path filter strings.
func expandBdFwFilters(ctx context.Context, filterList types.List) []string {
	if filterList.IsNull() || filterList.IsUnknown() {
		return nil
	}
	var filters []buildDefinitionFilterModel
	if diags := filterList.ElementsAs(ctx, &filters, false); diags.HasError() {
		return nil
	}
	var result []string
	for _, f := range filters {
		if !f.Include.IsNull() && !f.Include.IsUnknown() {
			var incl []string
			if diags := f.Include.ElementsAs(ctx, &incl, false); !diags.HasError() {
				for _, v := range incl {
					result = append(result, "+"+v)
				}
			}
		}
		if !f.Exclude.IsNull() && !f.Exclude.IsUnknown() {
			var excl []string
			if diags := f.Exclude.ElementsAs(ctx, &excl, false); !diags.HasError() {
				for _, v := range excl {
					result = append(result, "-"+v)
				}
			}
		}
	}
	return result
}
