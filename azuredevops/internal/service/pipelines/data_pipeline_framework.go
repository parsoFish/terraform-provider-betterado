package pipelines

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// ── Compile-time interface check ───────────────────────────────────────────────

var _ datasource.DataSource = (*PipelineDataSource)(nil)

// ── Data source struct ────────────────────────────────────────────────────────

// PipelineDataSource is the terraform-plugin-framework data source for betterado_pipeline.
type PipelineDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineDataSource returns a new datasource.DataSource for betterado_pipeline.
func NewPipelineDataSource() datasource.DataSource {
	return &PipelineDataSource{}
}

// ── State model ───────────────────────────────────────────────────────────────

// pipelineDataModel is the tfsdk state model for the betterado_pipeline data source.
type pipelineDataModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	PipelineID        types.Int64  `tfsdk:"pipeline_id"`
	PipelineVersion   types.Int64  `tfsdk:"pipeline_version"`
	Name              types.String `tfsdk:"name"`
	Folder            types.String `tfsdk:"folder"`
	ConfigurationType types.String `tfsdk:"configuration_type"`
	ConfigurationPath types.String `tfsdk:"configuration_path"`
	RepositoryID      types.String `tfsdk:"repository_id"`
	RepositoryType    types.String `tfsdk:"repository_type"`
	Revision          types.Int64  `tfsdk:"revision"`
	URL               types.String `tfsdk:"url"`
	WebURL            types.String `tfsdk:"web_url"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *PipelineDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *PipelineDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a Pipelines v2 pipeline (`_apis/pipelines`) from Azure DevOps, by `pipeline_id` or by `name`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The pipeline integer ID as a string (set as the data source ID).",
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the project the pipeline belongs to.",
			},
			"pipeline_id": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The integer ID of the pipeline. Exactly one of `pipeline_id` and `name` must be set.",
				Validators: []validator.Int64{
					int64validator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"pipeline_version": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "The revision of the pipeline to read. Defaults to the current revision.",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The name of the pipeline. Set it to look the pipeline up by name instead of `pipeline_id`.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"folder": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "The folder path of the pipeline. When set together with `name` it selects the pipeline in that folder " +
					"(needed when pipelines in different folders share a name).",
				Validators: []validator.String{
					stringvalidator.AlsoRequires(path.MatchRoot("name")),
				},
			},
			"configuration_type": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The configuration type of the pipeline.",
			},
			"configuration_path": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The path of the YAML pipeline definition file within the repository.",
			},
			"repository_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the repository that contains the pipeline's YAML file.",
			},
			"repository_type": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The type of the repository that contains the pipeline's YAML file (for example `azureReposGit` or `gitHub`).",
			},
			"revision": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The pipeline revision number.",
			},
			"url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The URL of the pipeline.",
			},
			"web_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The URL of the pipeline's page in the Azure DevOps portal.",
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *PipelineDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
	d.client = agg
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *PipelineDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline data source Read: provider client not configured")
		return
	}

	var model pipelineDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	var pipelineID int
	if model.PipelineID.IsNull() || model.PipelineID.IsUnknown() {
		found, err := findPipelineByName(ctx, d.client.PipelinesClient, project, model.Name.ValueString(), model.Folder)
		if err != nil {
			resp.Diagnostics.AddError("Error finding pipeline", err.Error())
			return
		}
		pipelineID = found
	} else {
		pipelineID = int(model.PipelineID.ValueInt64())
	}

	args := adoPipelines.GetPipelineArgs{Project: &project, PipelineId: &pipelineID}
	if !model.PipelineVersion.IsNull() && !model.PipelineVersion.IsUnknown() {
		version := int(model.PipelineVersion.ValueInt64())
		args.PipelineVersion = &version
	}
	pipeline, err := d.client.PipelinesClient.GetPipeline(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading pipeline", fmt.Sprintf("reading pipeline (ID: %d): %+v", pipelineID, err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, flattenPipelineDataModel(pipeline, model))...)
}

// pipelineListPageSize is the page size of the pipeline listing used to find a pipeline by name.
const pipelineListPageSize = 100

// pipelineListMaxPages bounds the listing so a service that never ends the continuation chain cannot hang a read.
const pipelineListMaxPages = 1000

// findPipelineByName lists the project's pipelines and returns the id of the one called name (in
// folder, when folder is set). No match and several matches are errors.
func findPipelineByName(ctx context.Context, pipelines adoPipelines.Client, project, name string, folder types.String) (int, error) {
	wantFolder := ""
	filterByFolder := !folder.IsNull() && !folder.IsUnknown()
	if filterByFolder {
		wantFolder = normalisePipelineFolder(folder.ValueString())
	}

	var matches []adoPipelines.Pipeline
	top := pipelineListPageSize
	var token *string
	for page := 0; page < pipelineListMaxPages; page++ {
		result, err := pipelines.ListPipelinesPage(ctx, adoPipelines.ListPipelinesArgs{
			Project:           &project,
			Top:               &top,
			ContinuationToken: token,
		})
		if err != nil {
			return 0, fmt.Errorf("listing pipelines of project %s: %w", project, err)
		}
		for _, candidate := range result.Value {
			if candidate.Name == nil || *candidate.Name != name || candidate.Id == nil {
				continue
			}
			if filterByFolder && (candidate.Folder == nil || normalisePipelineFolder(*candidate.Folder) != wantFolder) {
				continue
			}
			matches = append(matches, candidate)
		}
		if result.ContinuationToken == "" {
			return pickPipelineMatch(matches, name, folder)
		}
		next := result.ContinuationToken
		token = &next
	}
	return 0, fmt.Errorf("listing pipelines of project %s: more than %d pages", project, pipelineListMaxPages)
}

// pickPipelineMatch turns the list of name matches into the one pipeline id, or an error.
func pickPipelineMatch(matches []adoPipelines.Pipeline, name string, folder types.String) (int, error) {
	where := ""
	if !folder.IsNull() && !folder.IsUnknown() {
		where = fmt.Sprintf(" in folder %q", folder.ValueString())
	}
	switch len(matches) {
	case 0:
		return 0, fmt.Errorf("no pipeline named %q%s was found", name, where)
	case 1:
		return *matches[0].Id, nil
	default:
		folders := make([]string, 0, len(matches))
		for _, match := range matches {
			if match.Folder != nil {
				folders = append(folders, *match.Folder)
			}
		}
		return 0, fmt.Errorf("%d pipelines are named %q%s (folders: %s); set folder to choose one", len(matches), name, where, strings.Join(folders, ", "))
	}
}

// normalisePipelineFolder spells a pipeline folder the way the service does: backslash separated,
// a leading backslash, no trailing one (the root folder is a single backslash).
func normalisePipelineFolder(folder string) string {
	folder = strings.ReplaceAll(folder, "/", `\`)
	folder = strings.Trim(folder, `\`)
	return `\` + folder
}

// ── Flatten helper ────────────────────────────────────────────────────────────

// flattenPipelineDataModel returns the data source state for a pipeline response. A configured
// folder keeps its spelling when it names the same folder the service returned.
func flattenPipelineDataModel(p *adoPipelines.Pipeline, prior pipelineDataModel) pipelineDataModel {
	model := prior
	if p.Id != nil {
		model.ID = types.StringValue(strconv.Itoa(*p.Id))
		model.PipelineID = types.Int64Value(int64(*p.Id))
	}
	model.Name = pipelineDataString(p.Name)
	if p.Folder != nil && !prior.Folder.IsNull() && !prior.Folder.IsUnknown() &&
		normalisePipelineFolder(*p.Folder) == normalisePipelineFolder(prior.Folder.ValueString()) {
		model.Folder = prior.Folder
	} else {
		model.Folder = pipelineDataString(p.Folder)
	}
	if p.Revision != nil {
		model.Revision = types.Int64Value(int64(*p.Revision))
	}
	model.URL = pipelineDataString(p.Url)
	if p.Configuration != nil {
		model.ConfigurationType = pipelineDataString((*string)(p.Configuration.Type))
	} else {
		model.ConfigurationType = types.StringValue("")
	}
	model.ConfigurationPath = pipelineDataString(nil)
	if configPath, ok := pipelineConfiguredPath(p); ok {
		model.ConfigurationPath = types.StringValue(configPath)
	}
	model.RepositoryID = pipelineDataString(nil)
	if id, ok := pipelineRepositoryID(p); ok {
		model.RepositoryID = types.StringValue(id)
	}
	model.RepositoryType = pipelineDataString(nil)
	if repoType, ok := pipelineRepositoryType(p); ok {
		model.RepositoryType = types.StringValue(repoType)
	}
	model.WebURL = pipelineDataString(nil)
	if webURL, ok := pipelineWebURL(p); ok {
		model.WebURL = types.StringValue(webURL)
	}
	return model
}

// pipelineDataString is the state value of a string the service may leave out: an empty string.
func pipelineDataString(value *string) types.String {
	if value == nil {
		return types.StringValue("")
	}
	return types.StringValue(*value)
}
