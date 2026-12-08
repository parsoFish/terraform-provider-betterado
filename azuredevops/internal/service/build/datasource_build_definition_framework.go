package build

// datasource_build_definition_framework.go — terraform-plugin-framework implementation of
// data.betterado_build_definition.
//
// The SDKv2 DataBuildDefinition() in data_build_definition.go remains in place
// but its "betterado_build_definition" entry is removed from provider.go DataSourcesMap
// (commented with a migration note) to avoid "Invalid Provider Server Combination".
// The framework data source is registered in framework_provider.go DataSources().
//
// No build tag on this production file — only _test.go files carry //go:build.

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildDefinitionDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildDefinitionDataSource{}
)

// BuildDefinitionDataSource is the framework data source for data.betterado_build_definition.
type BuildDefinitionDataSource struct {
	client *client.AggregatedClient
}

// NewBuildDefinitionDataSource returns a new framework datasource.DataSource for data.betterado_build_definition.
func NewBuildDefinitionDataSource() datasource.DataSource {
	return &BuildDefinitionDataSource{}
}

// ── Model ────────────────────────────────────────────────────────────────────

// buildDefinitionDataSourceModel is the tfsdk model for the data source.
type buildDefinitionDataSourceModel struct {
	ID                    types.String `tfsdk:"id"`
	ProjectID             types.String `tfsdk:"project_id"`
	Name                  types.String `tfsdk:"name"`
	Path                  types.String `tfsdk:"path"`
	Revision              types.Int64  `tfsdk:"revision"`
	Repository            types.List   `tfsdk:"repository"`
	CITrigger             types.List   `tfsdk:"ci_trigger"`
	PullRequestTrigger    types.List   `tfsdk:"pull_request_trigger"`
	Variable              types.Set    `tfsdk:"variable"`
	AgentPoolName         types.String `tfsdk:"agent_pool_name"`
	AgentSpecification    types.String `tfsdk:"agent_specification"`
	JobAuthorizationScope types.String `tfsdk:"job_authorization_scope"`
	QueueStatus           types.String `tfsdk:"queue_status"`
	Schedules             types.List   `tfsdk:"schedules"`
	GatedCheckInTrigger   types.List   `tfsdk:"gated_check_in_trigger"`
	Jobs                  types.List   `tfsdk:"jobs"`

	DefinitionID           types.Int64  `tfsdk:"definition_id"`
	AgentPoolID            types.Int64  `tfsdk:"agent_pool_id"`
	AgentPoolIsHosted      types.Bool   `tfsdk:"agent_pool_is_hosted"`
	AuthoredBy             types.Object `tfsdk:"authored_by"`
	BadgeEnabled           types.Bool   `tfsdk:"badge_enabled"`
	BuildCompletionTrigger types.List   `tfsdk:"build_completion_trigger"`
	BuildNumberFormat      types.String `tfsdk:"build_number_format"`
	Comment                types.String `tfsdk:"comment"`
	CreatedDate            types.String `tfsdk:"created_date"`
	Demands                types.List   `tfsdk:"demands"`
	Description            types.String `tfsdk:"description"`
	DraftOf                types.Object `tfsdk:"draft_of"`
	Drafts                 types.List   `tfsdk:"drafts"`
	DropLocation           types.String `tfsdk:"drop_location"`
	JobCancelTimeoutMins   types.Int64  `tfsdk:"job_cancel_timeout_in_minutes"`
	JobTimeoutMins         types.Int64  `tfsdk:"job_timeout_in_minutes"`

	Option            types.List   `tfsdk:"option"`
	ProcessParameters types.List   `tfsdk:"process_parameters"`
	ProcessResources  types.Object `tfsdk:"process_resources"`
	ProcessType       types.Int64  `tfsdk:"process_type"`

	Properties     types.Map    `tfsdk:"properties"`
	RetentionRule  types.List   `tfsdk:"retention_rule"`
	Tags           types.Set    `tfsdk:"tags"`
	VariableGroups types.Set    `tfsdk:"variable_groups"`
	URI            types.String `tfsdk:"uri"`
	Type           types.String `tfsdk:"type"`
	WebURL         types.String `tfsdk:"web_url"`
	Quality        types.String `tfsdk:"quality"`
	QueueID        types.Int64  `tfsdk:"queue_id"`
	YamlErrors     types.List   `tfsdk:"yaml_errors"`
}

// ── Metadata / Schema ────────────────────────────────────────────────────────

func (d *BuildDefinitionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_definition"
}

func (d *BuildDefinitionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a build (pipeline) definition from an Azure DevOps project, by name or by definition ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the build definition.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the build definition belongs to.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the build definition to look up. Set exactly one of `name` and `definition_id`.",
				Validators:  []validator.String{stringvalidator.ExactlyOneOf(path.MatchRoot("definition_id"))},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: `The folder path of the build definition (e.g. "\\MyFolder"). Defaults to "\".`,
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision number of the build definition.",
			},
			"repository": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The repository block describing the source repository for the pipeline.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"yml_path": schema.StringAttribute{
							Computed:    true,
							Description: "The path of the YAML pipeline file in the repository.",
						},
						"repo_id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the repository.",
						},
						"repo_type": schema.StringAttribute{
							Computed:    true,
							Description: "The type of repository.",
						},
						"branch_name": schema.StringAttribute{
							Computed:    true,
							Description: "The default branch of the repository.",
						},
						"service_connection_id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the service connection used for the repository.",
						},
						"github_enterprise_url": schema.StringAttribute{
							Computed:    true,
							Description: "The URL of the GitHub Enterprise instance.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "The URL of the repository.",
						},
						"report_build_status": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether build status is reported to the repository host.",
						},
						"checkout_submodules": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether submodules are checked out.",
						},
						"clean": schema.StringAttribute{
							Computed:    true,
							Description: "Whether the target folder is cleaned before getting the code (`true` or `false`); null when the service holds none.",
						},
						"root_folder": schema.StringAttribute{
							Computed:    true,
							Description: "The root folder of the repository (the server path for Team Foundation Version Control).",
						},
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "Further repository properties the service stores with the definition, for example `fetchDepth`, `gitLfsSupport` or `labelSources`. `connectedServiceId` and `reportBuildStatus` have their own attributes.",
						},
					},
				},
			},
			"ci_trigger":               bddsDsCITriggerAttribute(),
			"pull_request_trigger":     bddsDsPRTriggerAttribute(),
			"gated_check_in_trigger":   bddsDsGatedTriggerAttribute(),
			"jobs":                     bddsDsJobsAttribute(),
			"build_completion_trigger": bddsDsCompletionTriggerAttribute(),
			"variable": schema.SetNestedAttribute{
				Computed:    true,
				Description: "The variables set on the build definition.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the variable.",
						},
						"value": schema.StringAttribute{
							Computed:    true,
							Description: "The value of the variable.",
						},
						"secret_value": schema.StringAttribute{
							Computed:    true,
							Sensitive:   true,
							Description: "The secret value of the variable. Always empty: the service does not return the value of a secret variable.",
						},
						"is_secret": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the variable is secret.",
						},
						"allow_override": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the variable can be overridden at queue time.",
						},
					},
				},
			},
			"agent_pool_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the agent pool used for builds.",
			},
			"agent_specification": schema.StringAttribute{
				Computed:    true,
				Description: "The agent specification (image) used for the build.",
			},
			"job_authorization_scope": schema.StringAttribute{
				Computed:    true,
				Description: "The authorization scope for the job.",
			},
			"queue_status": schema.StringAttribute{
				Computed:    true,
				Description: "The queue status of the build definition.",
			},
			"schedules": bddsDsSchedulesAttribute(),
		},
	}
	for name, a := range bddsDsFieldAttributes() {
		resp.Schema.Attributes[name] = a
	}
	for name, a := range bddsDsProcessAttributes() {
		resp.Schema.Attributes[name] = a
	}
	for name, a := range bddsDsReferenceAttributes() {
		resp.Schema.Attributes[name] = a
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *BuildDefinitionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("data.betterado_build_definition: expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

// ── Read ─────────────────────────────────────────────────────────────────────

func (d *BuildDefinitionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "data.betterado_build_definition Read: provider client not configured")
		return
	}

	var model buildDefinitionDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	def, findDiags := d.bddsDsFindDefinition(model)
	resp.Diagnostics.Append(findDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Populate model.
	model.ID = types.StringValue(strconv.Itoa(*def.Id))
	if def.Name != nil {
		model.Name = types.StringValue(*def.Name)
	}
	model.ProjectID = types.StringValue(projectID)

	if def.Path != nil {
		model.Path = types.StringValue(*def.Path)
	} else {
		model.Path = types.StringValue(`\`)
	}
	if def.Revision != nil {
		model.Revision = types.Int64Value(int64(*def.Revision))
	} else {
		model.Revision = types.Int64Value(0)
	}

	// Agent pool name.
	if def.Queue != nil && def.Queue.Pool != nil && def.Queue.Pool.Name != nil {
		model.AgentPoolName = types.StringValue(*def.Queue.Pool.Name)
	} else {
		model.AgentPoolName = types.StringValue("")
	}

	// Agent specification: the service echoes it for classic designer pipelines only.
	model.AgentSpecification = types.StringValue("")
	if spec := bdFwAgentSpecFromProcess(def.Process, types.StringNull()); !spec.IsNull() {
		model.AgentSpecification = spec
	}

	// Job authorization scope.
	if def.JobAuthorizationScope != nil {
		model.JobAuthorizationScope = types.StringValue(string(*def.JobAuthorizationScope))
	} else {
		model.JobAuthorizationScope = types.StringValue("")
	}

	// Queue status.
	if def.QueueStatus != nil {
		model.QueueStatus = types.StringValue(string(*def.QueueStatus))
	} else {
		model.QueueStatus = types.StringValue("")
	}

	// Repository.
	repoObjType := bddsDsRepoObjectType()
	if def.Repository != nil {
		repoObj, rDiags := bddsDsRepoToObject(def.Repository, def.Process)
		resp.Diagnostics.Append(rDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		listVal, lDiags := types.ListValue(repoObjType, []attr.Value{repoObj})
		resp.Diagnostics.Append(lDiags...)
		model.Repository = listVal
	} else {
		model.Repository = types.ListValueMust(repoObjType, []attr.Value{})
	}

	// Triggers.
	var triggers []interface{}
	if def.Triggers != nil {
		triggers = *def.Triggers
	}
	trig, trigErr := bddsDsFlattenTriggers(ctx, triggers)
	if trigErr != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("parsing the triggers of build definition %d: %s", *def.Id, trigErr))
		return
	}
	model.CITrigger, model.PullRequestTrigger, model.GatedCheckInTrigger = trig.ci, trig.pr, trig.gated
	model.BuildCompletionTrigger, model.Schedules = trig.completion, trig.schedules

	if err := bddsDsFlattenFields(ctx, def, &model); err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("mapping build definition %d: %s", *def.Id, err))
		return
	}

	// Designer jobs.
	jobs, jobsErr := bddsDsFlattenJobs(ctx, def.Process)
	if jobsErr != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("parsing the process of build definition %d: %s", *def.Id, jobsErr))
		return
	}
	model.Jobs = jobs

	if err := bddsDsFlattenProcess(ctx, def, len(jobs.Elements()) > 0, &model); err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("mapping the process of build definition %d: %s", *def.Id, err))
		return
	}

	if err := bddsDsFlattenReferences(ctx, def, &model); err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("mapping the references of build definition %d: %s", *def.Id, err))
		return
	}

	// Variables.
	varObjType := bddsDsVariableObjectType()
	varValues := []attr.Value{}
	if def.Variables != nil {
		for varName, varVal := range *def.Variables {
			value := ""
			secretValue := ""
			isSecret := false
			allowOverride := true
			if varVal.Value != nil {
				value = *varVal.Value
			}
			if varVal.IsSecret != nil {
				isSecret = *varVal.IsSecret
			}
			if varVal.AllowOverride != nil {
				allowOverride = *varVal.AllowOverride
			}
			varObj, vDiags := types.ObjectValue(varObjType.AttrTypes, map[string]attr.Value{
				"name":           types.StringValue(varName),
				"value":          types.StringValue(value),
				"secret_value":   types.StringValue(secretValue),
				"is_secret":      types.BoolValue(isSecret),
				"allow_override": types.BoolValue(allowOverride),
			})
			resp.Diagnostics.Append(vDiags...)
			varValues = append(varValues, varObj)
		}
	}
	varSet, vsDiags := types.SetValue(varObjType, varValues)
	resp.Diagnostics.Append(vsDiags...)
	model.Variable = varSet

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Object-type helpers ────────────────────────────────────────────────────────

func bddsDsRepoObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"yml_path":              types.StringType,
		"repo_id":               types.StringType,
		"repo_type":             types.StringType,
		"branch_name":           types.StringType,
		"service_connection_id": types.StringType,
		"github_enterprise_url": types.StringType,
		"url":                   types.StringType,
		"report_build_status":   types.BoolType,
		"checkout_submodules":   types.BoolType,
		"clean":                 types.StringType,
		"root_folder":           types.StringType,
		"properties":            types.MapType{ElemType: types.StringType},
	}}
}

func bddsDsVariableObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":           types.StringType,
		"value":          types.StringType,
		"secret_value":   types.StringType,
		"is_secret":      types.BoolType,
		"allow_override": types.BoolType,
	}}
}

// bddsDsRepoToObject converts a *build.BuildRepository and the definition process to an ObjectValue.
func bddsDsRepoToObject(repo *build.BuildRepository, process interface{}) (types.Object, diag.Diagnostics) {
	repoID := ""
	repoType := ""
	branchName := ""
	svcConnID := ""
	gheURL := ""
	url := ""
	reportStatus := true

	if repo.DefaultBranch != nil {
		branchName = *repo.DefaultBranch
	}
	if repo.Id != nil {
		repoID = *repo.Id
	}
	if repo.Type != nil {
		repoType = *repo.Type
	}
	if repo.Url != nil {
		url = *repo.Url
	}

	extraProps := map[string]string{}
	if repo.Properties != nil {
		for k, v := range *repo.Properties {
			if k != "connectedServiceId" && k != "reportBuildStatus" {
				extraProps[k] = v
			}
		}
		if v, ok := (*repo.Properties)["reportBuildStatus"]; ok {
			reportStatus = v != "false" && v != "False"
		}
		if v, ok := (*repo.Properties)["connectedServiceId"]; ok {
			svcConnID = v
		}
		if v, ok := (*repo.Properties)["githubEnterpriseUrl"]; ok {
			gheURL = v
		}
	}
	// The YAML file is part of the process, not of the repository.
	ymlPath := bdFwYamlFilename(process)

	return types.ObjectValue(bddsDsRepoObjectType().AttrTypes, map[string]attr.Value{
		"yml_path":              types.StringValue(ymlPath),
		"repo_id":               types.StringValue(repoID),
		"repo_type":             types.StringValue(repoType),
		"branch_name":           types.StringValue(branchName),
		"service_connection_id": types.StringValue(svcConnID),
		"github_enterprise_url": types.StringValue(gheURL),
		"url":                   types.StringValue(url),
		"report_build_status":   types.BoolValue(reportStatus),
		"checkout_submodules":   types.BoolValue(repo.CheckoutSubmodules != nil && *repo.CheckoutSubmodules),
		"clean":                 bdFwStringOrNull(repo.Clean),
		"root_folder":           bdFwStringOrNull(repo.RootFolder),
		"properties":            bdFwMapValue(extraProps),
	})
}
