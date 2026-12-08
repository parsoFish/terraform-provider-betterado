package pipelines

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoBuild "github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/statedefaults"
)

// ── Compile-time interface checks ─────────────────────────────────────────────

var (
	_ resource.Resource                     = (*PipelineResource)(nil)
	_ resource.ResourceWithConfigure        = (*PipelineResource)(nil)
	_ resource.ResourceWithImportState      = (*PipelineResource)(nil)
	_ resource.ResourceWithConfigValidators = (*PipelineResource)(nil)
)

// ── Static default helpers ────────────────────────────────────────────────────

type staticStringDefault struct{ value string }

func defaultString(v string) defaults.String { return staticStringDefault{v} }

func (d staticStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d staticStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%q`", d.value)
}

func (d staticStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// ── Plan modifier helpers ─────────────────────────────────────────────────────

// requiresReplaceModifier forces resource replacement when value changes.
type requiresReplaceModifier struct{}

func requiresReplace() planmodifier.String { return requiresReplaceModifier{} }

func (m requiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m requiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m requiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// useStateForUnknownModifier copies prior state when plan value is unknown.
type useStateForUnknownModifier struct{}

func useStateForUnknown() planmodifier.String { return useStateForUnknownModifier{} }

func (m useStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m useStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m useStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── Resource struct ───────────────────────────────────────────────────────────

// PipelineResource is the terraform-plugin-framework implementation of betterado_pipeline.
type PipelineResource struct {
	client *client.AggregatedClient
}

// NewPipelineResource returns a new resource.Resource for betterado_pipeline.
func NewPipelineResource() resource.Resource {
	return &PipelineResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *PipelineResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline"
}

// ── Schema ────────────────────────────────────────────────────────────────────

// pipelineGUIDPattern matches a service connection id.
var pipelineGUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (r *PipelineResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Pipelines v2 pipeline (`_apis/pipelines`) in Azure DevOps. " +
			"For classic build pipelines managed via the Build API, use `betterado_build_definition`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The pipeline integer ID as a string (set as the resource ID).",
				PlanModifiers:       []planmodifier.String{useStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the project in which the pipeline lives. Changing this forces a new resource.",
				PlanModifiers:       []planmodifier.String{requiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name of the pipeline.",
			},
			"folder": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The folder path of the pipeline. Defaults to `\\` (root folder).",
				Default:             defaultString(`\`),
			},
			"configuration_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "The configuration type. Allowed values: `" + strings.Join(pipelineConfigurationTypes, "`, `") +
					"`. Defaults to `yaml`. Changing this forces a new resource.",
				Default:       defaultString(pipelineConfigurationTypeYAML),
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators: []validator.String{
					stringvalidator.OneOf(pipelineConfigurationTypes...),
				},
			},
			"repo_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "The type of the repository that contains the YAML pipeline file. Allowed values: `" +
					strings.Join(pipelineRepositoryTypes, "`, `") + "`. Defaults to `azureReposGit`. Changing this forces a new resource.",
				Default:       defaultString(pipelineRepositoryTypeAzureRepos),
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators: []validator.String{
					stringvalidator.OneOf(pipelineRepositoryTypes...),
				},
			},
			"repo_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "The ID of the repository that contains the YAML pipeline file (the GUID of an Azure Repos Git repository). " +
					"When `configuration_type` is `yaml`, `yaml_path` and one of `repo_id` or `repo_name` are required. Changing this forces a new resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
			},
			"repo_name": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "The full name of the repository that contains the YAML pipeline file, for repositories identified by name " +
					"(for example `owner/repository` on GitHub). Changing this forces a new resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
			},
			"repo_service_connection_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "The ID of the service connection (for example a `betterado_serviceendpoint_github`) that grants access to the repository. " +
					"Needed for repositories outside Azure Repos. Changing this forces a new resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(pipelineGUIDPattern, "must be a service connection ID (a GUID)"),
				},
			},
			"yaml_path": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "The path of the YAML pipeline definition file within the repository (e.g. `/azure-pipelines.yml`). Required when `configuration_type` is `yaml`.",
			},
			"revision": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The pipeline revision number (optimistic concurrency token).",
			},
			"url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The URL of the pipeline.",
			},
			"web_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The URL of the pipeline's page in the Azure DevOps portal.",
				PlanModifiers:       []planmodifier.String{useStateForUnknown()},
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *PipelineResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── State model ───────────────────────────────────────────────────────────────

// pipelineModel is the Terraform state model for betterado_pipeline.
type pipelineModel struct {
	ID                      types.String `tfsdk:"id"`
	ProjectID               types.String `tfsdk:"project_id"`
	Name                    types.String `tfsdk:"name"`
	Folder                  types.String `tfsdk:"folder"`
	ConfigurationType       types.String `tfsdk:"configuration_type"`
	RepoType                types.String `tfsdk:"repo_type"`
	RepoID                  types.String `tfsdk:"repo_id"`
	RepoName                types.String `tfsdk:"repo_name"`
	RepoServiceConnectionID types.String `tfsdk:"repo_service_connection_id"`
	YAMLPath                types.String `tfsdk:"yaml_path"`
	Revision                types.Int64  `tfsdk:"revision"`
	URL                     types.String `tfsdk:"url"`
	WebURL                  types.String `tfsdk:"web_url"`
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *PipelineResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan pipelineModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := plan.ProjectID.ValueString()
	name := plan.Name.ValueString()
	folder := plan.Folder.ValueString()
	// State comes from the response to the write, never from a read issued straight after it.
	pipeline, err := r.client.PipelinesClient.CreatePipeline(ctx, adoPipelines.CreatePipelineArgs{
		Project: &project,
		InputParameters: &adoPipelines.CreatePipelineParameters{
			Name:          &name,
			Folder:        &folder,
			Configuration: expandPipelineConfiguration(plan),
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating pipeline", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, flattenPipeline(pipeline, plan))...)
}

func (r *PipelineResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model pipelineModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// An imported pipeline has only its id in state: nothing about it was ever written by this
	// provider, so nothing the service did not report is made up for it.
	imported := model.Name.IsNull()
	project := model.ProjectID.ValueString()
	pipelineID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid pipeline ID", err.Error())
		return
	}

	pipeline, err := r.client.PipelinesClient.GetPipeline(ctx, adoPipelines.GetPipelineArgs{
		Project:    &project,
		PipelineId: &pipelineID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading pipeline", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, flattenPipeline(pipeline, model))...)
	// repo_type is read from the service whenever it names one. A state written before repo_type
	// existed holds null when the service names none; the default is what a new pipeline holds,
	// and replacing the pipeline for it would be wrong. An import has no such state: stays null.
	if !imported {
		resp.Diagnostics.Append(statedefaults.FillNull(ctx, &resp.State, "repo_type")...)
	}
}

func (r *PipelineResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan pipelineModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state pipelineModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := plan.ProjectID.ValueString()
	pipelineID, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid pipeline ID", err.Error())
		return
	}

	updated, err := updatePipeline(ctx, r.client.BuildClient, r.client.PipelinesClient, project, pipelineID, state, plan, pipelineReadAfterWrite)
	if err != nil {
		resp.Diagnostics.AddError("Error updating pipeline", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, flattenPipeline(updated, plan))...)
}

func (r *PipelineResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model pipelineModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	pipelineID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid pipeline ID", err.Error())
		return
	}

	err = deletePipeline(ctx, r.client, project, pipelineID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting pipeline", err.Error())
		return
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState supports `terraform import betterado_pipeline.x "<project_id>/<pipeline_id>"`.
// Only the identifying attributes are set here; the Read that follows populates the rest.
func (r *PipelineResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, pipelineID, err := parsePipelineImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), pipelineID)...)
}

// parsePipelineImportID splits "<project_id>/<pipeline_id>" and validates both parts.
func parsePipelineImportID(id string) (projectID, pipelineID string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("expected format '<project_id>/<pipeline_id>', got %q", id)
	}
	if _, convErr := strconv.Atoi(parts[1]); convErr != nil {
		return "", "", fmt.Errorf("pipeline id %q in import ID %q is not a number", parts[1], id)
	}
	return parts[0], parts[1], nil
}

// ── Update helpers ────────────────────────────────────────────────────────────

// deletePipeline removes the pipeline by deleting its backing build definition.
//
// The Pipelines v2 REST API (_apis/pipelines) does NOT support HTTP DELETE —
// the endpoint returns "The requested resource does not support http method
// 'DELETE'". Every YAML pipeline created via _apis/pipelines is backed by a
// Build Definition with the same integer ID, so we use the Build Definitions
// API (_apis/build/definitions/{id}) which does support DELETE.
func deletePipeline(ctx context.Context, agg *client.AggregatedClient, project string, pipelineID int) error {
	return agg.BuildClient.DeleteDefinition(ctx, adoBuild.DeleteDefinitionArgs{
		Project:      &project,
		DefinitionId: &pipelineID,
	})
}
