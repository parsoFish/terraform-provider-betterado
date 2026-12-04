package build

// resource_build_definition_framework_read.go — API -> model (Read / flatten) for
// betterado_build_definition.

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

var (
	bdFwRepoObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"yml_path":              types.StringType,
		"repo_id":               types.StringType,
		"repo_type":             types.StringType,
		"branch_name":           types.StringType,
		"service_connection_id": types.StringType,
		"github_enterprise_url": types.StringType,
		"url":                   types.StringType,
		"report_build_status":   types.BoolType,
		"name":                  types.StringType,
		"checkout_submodules":   types.BoolType,
		"clean":                 types.StringType,
		"root_folder":           types.StringType,
		"properties":            types.MapType{ElemType: types.StringType},
	}}
	bdFwVarObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":           types.StringType,
		"value":          types.StringType,
		"secret_value":   types.StringType,
		"is_secret":      types.BoolType,
		"allow_override": types.BoolType,
	}}
	bdFwAuthoredByObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":           types.StringType,
		"display_name": types.StringType,
		"unique_name":  types.StringType,
	}}
	bdFwDefRefObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":   types.Int64Type,
		"name": types.StringType,
	}}
)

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
		// latestBuild and latestCompletedBuild are only returned on request.
		IncludeLatestBuilds: converter.Bool(true),
		// The property bag is only returned when asked for; "*" asks for all of it.
		PropertyFilters: &[]string{"*"},
	})
	if apiErr != nil {
		if utils.ResponseWasNotFound(apiErr) {
			removeResource(r.client.Ctx)
			return nil
		}
		return fmt.Errorf("reading build definition (id: %s): %w", defIDStr, apiErr)
	}
	if err := flattenBdFwDefinition(ctx, def, projectID, model); err != nil {
		return err
	}
	latest, err := flattenBdFwLatestBuild(def.LatestBuild)
	if err != nil {
		return err
	}
	model.LatestBuild = latest
	completed, err := flattenBdFwLatestBuild(def.LatestCompletedBuild)
	if err != nil {
		return fmt.Errorf("latest_completed_build: %w", err)
	}
	model.LatestCompletedBuild = completed
	return nil
}

// flattenBdFwDefinition maps an API definition onto the model.
func flattenBdFwDefinition(ctx context.Context, def *build.BuildDefinition, projectID string, model *buildDefinitionModel) error {
	if def.Id == nil {
		return fmt.Errorf("the service returned a build definition without an id")
	}
	model.ID = types.StringValue(strconv.Itoa(*def.Id))
	model.ProjectID = types.StringValue(projectID)
	if def.Name != nil {
		model.Name = types.StringValue(*def.Name)
	}
	if def.Path != nil {
		model.Path = types.StringValue(*def.Path)
	}
	if def.Revision != nil {
		model.Revision = types.Int64Value(int64(*def.Revision))
	}
	if def.JobAuthorizationScope != nil {
		model.JobAuthorizationScope = types.StringValue(string(*def.JobAuthorizationScope))
	}
	if def.QueueStatus != nil {
		model.QueueStatus = types.StringValue(string(*def.QueueStatus))
	}
	// skip_first_run is a create-time switch the service never stores: default it after an import.
	if model.SkipFirstRun.IsNull() || model.SkipFirstRun.IsUnknown() {
		model.SkipFirstRun = types.BoolValue(true)
	}

	flattenBdFwQueue(def, model)

	if def.Repository != nil {
		repoList, err := flattenBdFwRepository(ctx, def, model.Repository)
		if err != nil {
			return err
		}
		model.Repository = repoList
	}

	varSet, err := flattenBdFwVariables(ctx, def.Variables, model.Variable)
	if err != nil {
		return err
	}
	model.Variable = varSet

	model.AgentSpecification = bdFwAgentSpecFromProcess(def.Process, model.AgentSpecification)

	jobs, err := flattenBdFwJobs(ctx, def.Process, model.Jobs)
	if err != nil {
		return fmt.Errorf("parsing the process phases of the API response: %w", err)
	}
	model.Jobs = jobs

	if err := flattenBdFwExtras(ctx, def, model); err != nil {
		return err
	}
	if err := flattenBdFwOptionalBlocks(ctx, def, model); err != nil {
		return err
	}

	var triggers []interface{}
	if def.Triggers != nil {
		triggers = *def.Triggers
	}
	if err := (&BuildDefinitionResource{}).flattenTriggersIntoModel(ctx, triggers, model); err != nil {
		return fmt.Errorf("parsing triggers from API response: %w", err)
	}
	return nil
}

// flattenBdFwOptionalBlocks maps the option, retention_rule, process_parameters, properties,
// process_type and read-only process attributes.
func flattenBdFwOptionalBlocks(ctx context.Context, def *build.BuildDefinition, model *buildDefinitionModel) error {
	var err error
	if model.Option, err = flattenBdFwOptions(ctx, def.Options, model.Option); err != nil {
		return err
	}
	if model.RetentionRule, err = flattenBdFwRetentionRules(ctx, def.RetentionRules); err != nil {
		return err
	}
	if model.ProcessParameters, err = flattenBdFwProcessParameters(ctx, def.ProcessParameters, model.ProcessParameters); err != nil {
		return err
	}
	flattenBdFwReferences(def, model)
	model.Properties = bdFwMapFromAPI(bdFwDefinitionProperties(def.Properties), model.Properties)
	model.ProcessType = flattenBdFwProcessType(def.Process, bdFwKnown(model.Jobs) && len(model.Jobs.Elements()) > 0, model.ProcessType)
	return flattenBdFwComputed(def, model)
}

func flattenBdFwQueue(def *build.BuildDefinition, model *buildDefinitionModel) {
	model.AgentPoolID = types.Int64Null()
	model.AgentPoolIsHosted = types.BoolNull()
	if def.Queue == nil || def.Queue.Pool == nil {
		return
	}
	pool := def.Queue.Pool
	if pool.Name != nil {
		model.AgentPoolName = types.StringValue(*pool.Name)
	}
	if pool.Id != nil {
		model.AgentPoolID = types.Int64Value(int64(*pool.Id))
	}
	if pool.IsHosted != nil {
		model.AgentPoolIsHosted = types.BoolValue(*pool.IsHosted)
	}
}

// bdFwYamlFilename extracts process.yamlFilename. The SDK decodes Process as interface{}, so
// the live response arrives as a map; the typed *build.YamlProcess is accepted too.
func bdFwYamlFilename(process interface{}) string {
	switch p := process.(type) {
	case map[string]interface{}:
		if name, ok := p["yamlFilename"].(string); ok {
			return name
		}
	case *build.YamlProcess:
		if p != nil && p.YamlFilename != nil {
			return *p.YamlFilename
		}
	case build.YamlProcess:
		if p.YamlFilename != nil {
			return *p.YamlFilename
		}
	}
	return ""
}

// bdFwAgentSpecFromProcess reads process.target.agentSpecification.identifier when the
// service echoes it, otherwise keeps the prior value (the service drops it for YAML pipelines).
func bdFwAgentSpecFromProcess(process interface{}, prior types.String) types.String {
	if p, ok := process.(map[string]interface{}); ok {
		if target, ok := p["target"].(map[string]interface{}); ok {
			if spec, ok := target["agentSpecification"].(map[string]interface{}); ok {
				if id, ok := spec["identifier"].(string); ok && id != "" {
					return types.StringValue(id)
				}
			}
		}
	}
	if prior.IsUnknown() {
		return types.StringNull()
	}
	return prior
}

func flattenBdFwRepository(ctx context.Context, def *build.BuildDefinition, prior types.List) (types.List, error) {
	repo := def.Repository
	rm := buildDefinitionRepositoryModel{
		RepoID:              bdFwStringOrEmpty(repo.Id),
		RepoType:            bdFwStringOrEmpty(repo.Type),
		BranchName:          bdFwStringOrEmpty(repo.DefaultBranch),
		URL:                 bdFwStringOrEmpty(repo.Url),
		Name:                bdFwStringOrEmpty(repo.Name),
		ServiceConnectionID: types.StringValue(""),
		ReportBuildStatus:   types.BoolValue(true),
		YmlPath:             types.StringValue(bdFwYamlFilename(def.Process)),
		GithubEnterpriseURL: types.StringValue(""),
		CheckoutSubmodules:  types.BoolValue(repo.CheckoutSubmodules != nil && *repo.CheckoutSubmodules),
		Clean:               bdFwStringOrNull(repo.Clean),
		RootFolder:          bdFwStringOrNull(repo.RootFolder),
	}
	var priorRepo buildDefinitionRepositoryModel
	if !prior.IsNull() && !prior.IsUnknown() {
		var existing []buildDefinitionRepositoryModel
		if diags := prior.ElementsAs(ctx, &existing, false); !diags.HasError() && len(existing) > 0 {
			priorRepo = existing[0]
		}
	}
	var extraProps map[string]string
	if repo.Properties != nil {
		props := *repo.Properties
		if sc, ok := props["connectedServiceId"]; ok {
			rm.ServiceConnectionID = types.StringValue(sc)
		}
		if rbs, ok := props["reportBuildStatus"]; ok {
			rm.ReportBuildStatus = types.BoolValue(rbs == "true")
		}
		extraProps = make(map[string]string, len(props))
		for k, v := range props {
			if k != "connectedServiceId" && k != "reportBuildStatus" {
				extraProps[k] = v
			}
		}
	}
	rm.Properties = bdFwMapFromAPI(extraProps, priorRepo.Properties)
	// github_enterprise_url is not returned by the API: preserve it from state.
	if !priorRepo.GithubEnterpriseURL.IsNull() && !priorRepo.GithubEnterpriseURL.IsUnknown() {
		rm.GithubEnterpriseURL = priorRepo.GithubEnterpriseURL
	}
	list, diags := types.ListValueFrom(ctx, bdFwRepoObjType, []buildDefinitionRepositoryModel{rm})
	if diags.HasError() {
		return types.ListNull(bdFwRepoObjType), fmt.Errorf("converting repository to list value: %s", diags)
	}
	return list, nil
}

// flattenBdFwVariables maps the API variable map onto the variable set. The API never returns
// secret values, so secret_value is preserved from the prior state. Attributes whose API value
// equals the schema default fold back to null when the prior value was null, so a configuration
// that omits them stays stable. An API response with no variables yields an empty set, so
// out-of-band removal of every variable is seen as drift.
func flattenBdFwVariables(ctx context.Context, apiVars *map[string]build.BuildDefinitionVariable, prior types.Set) (types.Set, error) {
	if apiVars == nil || len(*apiVars) == 0 {
		return types.SetValueMust(bdFwVarObjType, []attr.Value{}), nil
	}
	priorByName := map[string]buildDefinitionVariableModel{}
	if !prior.IsNull() && !prior.IsUnknown() {
		var existing []buildDefinitionVariableModel
		if diags := prior.ElementsAs(ctx, &existing, false); !diags.HasError() {
			for _, ev := range existing {
				priorByName[ev.Name.ValueString()] = ev
			}
		}
	}
	vars := make([]buildDefinitionVariableModel, 0, len(*apiVars))
	for name, v := range *apiVars {
		vars = append(vars, flattenBdFwVariable(name, v, priorByName[name]))
	}
	set, diags := types.SetValueFrom(ctx, bdFwVarObjType, vars)
	if diags.HasError() {
		return types.SetNull(bdFwVarObjType), fmt.Errorf("converting variables to set value: %s", diags)
	}
	return set, nil
}

// flattenBdFwVariable maps one API variable; prior is the zero value when the variable is new.
func flattenBdFwVariable(name string, v build.BuildDefinitionVariable, prior buildDefinitionVariableModel) buildDefinitionVariableModel {
	isSecret := v.IsSecret != nil && *v.IsSecret
	allowOverride := v.AllowOverride != nil && *v.AllowOverride
	apiValue := ""
	if v.Value != nil && !isSecret {
		apiValue = *v.Value
	}

	vm := buildDefinitionVariableModel{
		Name:          types.StringValue(name),
		IsSecret:      types.BoolValue(isSecret),
		AllowOverride: types.BoolValue(allowOverride),
		Value:         types.StringValue(apiValue),
		SecretValue:   types.StringNull(),
	}
	if !isSecret && prior.IsSecret.IsNull() {
		vm.IsSecret = types.BoolNull()
	}
	if allowOverride && prior.AllowOverride.IsNull() {
		vm.AllowOverride = types.BoolNull()
	}
	if apiValue == "" && (prior.Value.IsNull() || prior.Value.ValueString() != "") {
		vm.Value = types.StringNull()
	}
	if !prior.SecretValue.IsNull() && !prior.SecretValue.IsUnknown() {
		vm.SecretValue = prior.SecretValue
	}
	return vm
}

// flattenBdFwExtras maps the optional and computed top-level attributes.
func flattenBdFwExtras(ctx context.Context, def *build.BuildDefinition, model *buildDefinitionModel) error {
	model.Description = bdFwStringFromAPI(def.Description, model.Description)
	model.Comment = bdFwStringFromAPI(def.Comment, model.Comment)
	if def.BuildNumberFormat != nil && *def.BuildNumberFormat != "" {
		model.BuildNumberFormat = types.StringValue(*def.BuildNumberFormat)
	} else {
		model.BuildNumberFormat = types.StringNull()
	}
	// The service does not echo dropLocation for YAML pipelines: keep the configured value.
	if def.DropLocation != nil && *def.DropLocation != "" {
		model.DropLocation = types.StringValue(*def.DropLocation)
	} else if model.DropLocation.IsUnknown() {
		model.DropLocation = types.StringNull()
	}
	model.BadgeEnabled = types.BoolValue(def.BadgeEnabled != nil && *def.BadgeEnabled)
	model.JobTimeoutInMinutes = bdFwInt64FromAPI(def.JobTimeoutInMinutes)
	model.JobCancelTimeoutInMinutes = bdFwInt64FromAPI(def.JobCancelTimeoutInMinutes)

	demands, err := flattenBdFwDemands(ctx, def.Demands, model.Demands)
	if err != nil {
		return err
	}
	model.Demands = demands

	model.CreatedDate = types.StringNull()
	if def.CreatedDate != nil {
		model.CreatedDate = types.StringValue(def.CreatedDate.Time.UTC().Format(time.RFC3339Nano))
	}

	model.AuthoredBy = types.ObjectNull(bdFwAuthoredByObjType.AttrTypes)
	if ab := def.AuthoredBy; ab != nil {
		obj, diags := types.ObjectValue(bdFwAuthoredByObjType.AttrTypes, map[string]attr.Value{
			"id":           bdFwStringOrNull(ab.Id),
			"display_name": bdFwStringOrNull(ab.DisplayName),
			"unique_name":  bdFwStringOrNull(ab.UniqueName),
		})
		if diags.HasError() {
			return fmt.Errorf("converting authored_by: %s", diags)
		}
		model.AuthoredBy = obj
	}

	model.DraftOf = types.ObjectNull(bdFwDefRefObjType.AttrTypes)
	if def.DraftOf != nil {
		obj, diags := bdFwDefRefObject(def.DraftOf)
		if diags != "" {
			return fmt.Errorf("converting draft_of: %s", diags)
		}
		model.DraftOf = obj
	}

	drafts := []attr.Value{}
	if def.Drafts != nil {
		for i := range *def.Drafts {
			obj, diags := bdFwDefRefObject(&(*def.Drafts)[i])
			if diags != "" {
				return fmt.Errorf("converting drafts: %s", diags)
			}
			drafts = append(drafts, obj)
		}
	}
	model.Drafts = types.ListValueMust(bdFwDefRefObjType, drafts)
	return nil
}

func bdFwDefRefObject(ref *build.DefinitionReference) (types.Object, string) {
	id := types.Int64Null()
	if ref.Id != nil {
		id = types.Int64Value(int64(*ref.Id))
	}
	obj, diags := types.ObjectValue(bdFwDefRefObjType.AttrTypes, map[string]attr.Value{
		"id":   id,
		"name": bdFwStringOrNull(ref.Name),
	})
	if diags.HasError() {
		return types.ObjectNull(bdFwDefRefObjType.AttrTypes), fmt.Sprint(diags)
	}
	return obj, ""
}

// flattenBdFwDemands maps the API demand strings onto the demands list. No demands stays null
// unless the prior value was an explicit empty list.
func flattenBdFwDemands(ctx context.Context, apiDemands *[]interface{}, prior types.List) (types.List, error) {
	var demands []string
	if apiDemands != nil {
		for _, d := range *apiDemands {
			if s, ok := d.(string); ok {
				demands = append(demands, s)
			}
		}
	}
	if len(demands) == 0 {
		if !prior.IsNull() && !prior.IsUnknown() && len(prior.Elements()) == 0 {
			return prior, nil
		}
		return types.ListNull(types.StringType), nil
	}
	list, diags := types.ListValueFrom(ctx, types.StringType, demands)
	if diags.HasError() {
		return types.ListNull(types.StringType), fmt.Errorf("converting demands: %s", diags)
	}
	return list, nil
}

// bdFwStringFromAPI maps an optional API string onto a model value: a present value wins; an
// absent value keeps an explicit empty string and otherwise becomes null.
func bdFwStringFromAPI(api *string, prior types.String) types.String {
	if api != nil && *api != "" {
		return types.StringValue(*api)
	}
	if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() == "" {
		return prior
	}
	return types.StringNull()
}

func bdFwStringOrEmpty(s *string) types.String {
	if s == nil {
		return types.StringValue("")
	}
	return types.StringValue(*s)
}

func bdFwStringOrNull(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func bdFwInt64FromAPI(n *int) types.Int64 {
	if n == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*n))
}
