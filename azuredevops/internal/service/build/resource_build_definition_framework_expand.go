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
	var repos []buildDefinitionRepositoryModel
	if !model.Repository.IsNull() && !model.Repository.IsUnknown() {
		if diags := model.Repository.ElementsAs(ctx, &repos, false); diags.HasError() {
			return nil, fmt.Errorf("expanding repository attributes")
		}
	}
	if len(repos) != 1 {
		return nil, fmt.Errorf("exactly one repository block is required; got %d", len(repos))
	}
	repo := repos[0]

	phases, err := bdFwExpandJobs(ctx, model.Jobs)
	if err != nil {
		return nil, err
	}

	repoID := repo.RepoID.ValueString()
	repoType := repo.RepoType.ValueString()
	repoURL := repo.URL.ValueString()
	branchName := repo.BranchName.ValueString()
	ymlPath := repo.YmlPath.ValueString()

	if repoType == "GitHub" && repoURL == "" {
		repoURL = fmt.Sprintf("https://github.com/%s.git", repoID)
	}
	if gheURL := repo.GithubEnterpriseURL.ValueString(); gheURL != "" {
		repoURL = gheURL
	}

	var defIDRef *int
	if idStr != "" {
		n, err := strconv.Atoi(idStr)
		if err != nil {
			return nil, fmt.Errorf("invalid build definition id %q: %w", idStr, err)
		}
		defIDRef = &n
	}

	queueStatusStr := model.QueueStatus.ValueString()
	if queueStatusStr == "" {
		queueStatusStr = string(build.DefinitionQueueStatusValues.Enabled)
	}
	queueStatus := build.DefinitionQueueStatus(queueStatusStr)

	repoProps, err := expandBdFwRepositoryProperties(ctx, repo)
	if err != nil {
		return nil, err
	}

	def := build.BuildDefinition{
		Id:   defIDRef,
		Name: converter.String(model.Name.ValueString()),
		Path: converter.String(model.Path.ValueString()),
		Repository: &build.BuildRepository{
			Url: &repoURL,
			Id:  &repoID,
			// The service normalises the name from the repository itself (Azure Repos) or
			// takes the "owner/repo" full name (GitHub); repo_id carries that value.
			Name:          &repoID,
			DefaultBranch: &branchName,
			Type:          &repoType,
			Properties:    &repoProps,
			// The checkout options are sent only when set: the service decides the rest.
			Clean:              bdFwStringPtr(repo.Clean),
			CheckoutSubmodules: bdFwBoolPtr(repo.CheckoutSubmodules),
			RootFolder:         bdFwStringPtr(repo.RootFolder),
		},
		Process:     expandBdFwProcess(ymlPath, model.AgentSpecification, phases),
		QueueStatus: &queueStatus,
		Type:        &build.DefinitionTypeValues.Build,
		Quality:     &build.DefinitionQualityValues.Definition,
	}

	// Only send the revision when it is known (update); a create has none.
	if rev := model.Revision.ValueInt64(); !model.Revision.IsNull() && !model.Revision.IsUnknown() && rev > 0 {
		def.Revision = converter.Int(int(rev))
	}

	if agentPool := model.AgentPoolName.ValueString(); agentPool != "" {
		def.Queue = &build.AgentPoolQueue{
			Name: &agentPool,
			Pool: &build.TaskAgentPoolReference{Name: &agentPool},
		}
	}

	if scope := model.JobAuthorizationScope.ValueString(); scope != "" {
		s := build.BuildAuthorizationScope(scope)
		def.JobAuthorizationScope = &s
	}

	if err := expandBdFwExtras(ctx, model, &def); err != nil {
		return nil, err
	}
	if err := expandBdFwOptionalBlocks(ctx, model, &def); err != nil {
		return nil, err
	}
	if err := expandBdFwReferences(ctx, model, &def); err != nil {
		return nil, err
	}

	vars, err := expandBdFwVariables(ctx, model.Variable)
	if err != nil {
		return nil, err
	}
	def.Variables = vars

	triggers, err := expandBdFwTriggers(ctx, model)
	if err != nil {
		return nil, err
	}
	if len(triggers) > 0 {
		def.Triggers = &triggers
	}
	return &def, nil
}

// expandBdFwProcess builds the process. With jobs it is a classic designer process (type 1) whose
// phases are the jobs; otherwise the YAML process. When agent_specification is set the process
// is sent as a map carrying process.target.agentSpecification, the shape the service reads for
// designer pipelines (it drops the target for YAML pipelines).
func expandBdFwProcess(ymlPath string, agentSpec types.String, phases []interface{}) interface{} {
	if len(phases) > 0 {
		process := map[string]interface{}{"type": designerProcessType, "phases": phases}
		if bdFwKnown(agentSpec) && agentSpec.ValueString() != "" {
			process["target"] = map[string]interface{}{
				"agentSpecification": map[string]interface{}{"identifier": agentSpec.ValueString()},
			}
		}
		return process
	}
	if agentSpec.IsNull() || agentSpec.IsUnknown() || agentSpec.ValueString() == "" {
		return &build.YamlProcess{YamlFilename: &ymlPath}
	}
	return map[string]interface{}{
		"type":         2,
		"yamlFilename": ymlPath,
		"target": map[string]interface{}{
			"agentSpecification": map[string]interface{}{"identifier": agentSpec.ValueString()},
		},
	}
}

// expandBdFwVariables converts the variable set to the API map. A null or empty set yields nil.
func expandBdFwVariables(ctx context.Context, set types.Set) (*map[string]build.BuildDefinitionVariable, error) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	var vars []buildDefinitionVariableModel
	if diags := set.ElementsAs(ctx, &vars, false); diags.HasError() {
		return nil, fmt.Errorf("expanding variable attributes")
	}
	if len(vars) == 0 {
		return nil, nil
	}
	varMap := make(map[string]build.BuildDefinitionVariable, len(vars))
	for _, v := range vars {
		isSecret := v.IsSecret.ValueBool()
		// allow_override defaults to true when unset.
		allowOverride := v.AllowOverride.IsNull() || v.AllowOverride.IsUnknown() || v.AllowOverride.ValueBool()
		val := v.Value.ValueString()
		if isSecret {
			val = v.SecretValue.ValueString()
		}
		varMap[v.Name.ValueString()] = build.BuildDefinitionVariable{
			IsSecret:      &isSecret,
			AllowOverride: &allowOverride,
			Value:         &val,
		}
	}
	return &varMap, nil
}

// expandBdFwExtras applies the optional top-level scalar attributes.
func expandBdFwExtras(ctx context.Context, model buildDefinitionModel, def *build.BuildDefinition) error {
	def.Description = bdFwStringPtr(model.Description)
	def.BuildNumberFormat = bdFwStringPtr(model.BuildNumberFormat)
	def.Comment = bdFwStringPtr(model.Comment)
	def.DropLocation = bdFwStringPtr(model.DropLocation)
	if !model.BadgeEnabled.IsNull() && !model.BadgeEnabled.IsUnknown() {
		def.BadgeEnabled = converter.Bool(model.BadgeEnabled.ValueBool())
	}
	def.JobTimeoutInMinutes = bdFwIntPtr(model.JobTimeoutInMinutes)
	def.JobCancelTimeoutInMinutes = bdFwIntPtr(model.JobCancelTimeoutInMinutes)

	if !model.Demands.IsNull() && !model.Demands.IsUnknown() {
		var demands []string
		if diags := model.Demands.ElementsAs(ctx, &demands, false); diags.HasError() {
			return fmt.Errorf("expanding demands")
		}
		if len(demands) > 0 {
			raw := make([]interface{}, len(demands))
			for i, d := range demands {
				raw[i] = d
			}
			def.Demands = &raw
		}
	}
	return nil
}

// expandBdFwRepositoryProperties builds repository.properties: the two attributes with their own
// schema entries plus the free-form ones.
func expandBdFwRepositoryProperties(ctx context.Context, repo buildDefinitionRepositoryModel) (map[string]string, error) {
	props := map[string]string{}
	if bdFwKnown(repo.Properties) {
		if diags := repo.Properties.ElementsAs(ctx, &props, false); diags.HasError() {
			return nil, fmt.Errorf("expanding repository.properties")
		}
	}
	props["connectedServiceId"] = repo.ServiceConnectionID.ValueString()
	props["reportBuildStatus"] = strconv.FormatBool(repo.ReportBuildStatus.ValueBool())
	return props, nil
}

func bdFwBoolPtr(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	b := v.ValueBool()
	return &b
}

func bdFwStringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

func bdFwIntPtr(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	n := int(v.ValueInt64())
	return &n
}
