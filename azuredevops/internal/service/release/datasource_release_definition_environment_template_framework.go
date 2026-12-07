package release

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseenvtemplate"
)

// Ensure interface compliance.
var _ datasource.DataSource = &releaseEnvTemplateDataSource{}

// releaseEnvTemplateDataSource is the terraform-plugin-framework data source for
// betterado_release_definition_environment_template.
type releaseEnvTemplateDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseEnvTemplateDataSource returns a new framework data source for
// betterado_release_definition_environment_template.
func NewReleaseEnvTemplateDataSource() datasource.DataSource {
	return &releaseEnvTemplateDataSource{}
}

// releaseEnvTemplateDataModel is the tfsdk model of the data source.
type releaseEnvTemplateDataModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Category    types.String `tfsdk:"category"`
	IconTaskID  types.String `tfsdk:"icon_task_id"`
	IconURI     types.String `tfsdk:"icon_uri"`
	CanDelete   types.Bool   `tfsdk:"can_delete"`
	IsDeleted   types.Bool   `tfsdk:"is_deleted"`
}

func (d *releaseEnvTemplateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition_environment_template"
}

func (d *releaseEnvTemplateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one release stage template (release definition environment template) of an Azure DevOps project, by id or by name. Built-in templates (for example `Empty job`) can be read too.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the project.",
			},
			"id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The UUID of the template. Exactly one of `id` and `name` must be set.",
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The name of the template. Exactly one of `id` and `name` must be set.",
			},
			"description": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The description of the template.",
			},
			"category": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The category of the template.",
			},
			"icon_task_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the task whose icon represents the template.",
			},
			"icon_uri": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The URI of the template's icon.",
			},
			"can_delete": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the template can be deleted (false for built-in templates).",
			},
			"is_deleted": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the template is deleted.",
			},
		},
	}
}

func (d *releaseEnvTemplateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *releaseEnvTemplateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseEnvTemplateClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition_environment_template data source Read: provider client not configured")
		return
	}
	var model releaseEnvTemplateDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	var tpl *releaseapi.ReleaseDefinitionEnvironmentTemplate
	var err error
	if releaseEnvTemplateKnown(model.ID) && model.ID.ValueString() != "" {
		tpl, err = d.readByID(ctx, projectID, model.ID.ValueString())
	} else {
		tpl, err = d.readByName(ctx, projectID, model.Name.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	out := releaseEnvTemplateDataModel{
		ProjectID:   types.StringValue(projectID),
		ID:          types.StringValue(""),
		Name:        types.StringValue(releaseEnvTemplateStringOrEmpty(tpl.Name)),
		Description: types.StringValue(releaseEnvTemplateStringOrEmpty(tpl.Description)),
		Category:    types.StringValue(releaseEnvTemplateStringOrEmpty(tpl.Category)),
		IconTaskID:  types.StringValue(""),
		IconURI:     types.StringValue(releaseEnvTemplateStringOrEmpty(tpl.IconUri)),
		CanDelete:   types.BoolValue(tpl.CanDelete != nil && *tpl.CanDelete),
		IsDeleted:   types.BoolValue(tpl.IsDeleted != nil && *tpl.IsDeleted),
	}
	if tpl.Id != nil {
		out.ID = types.StringValue(tpl.Id.String())
	}
	if tpl.IconTaskId != nil {
		out.IconTaskID = types.StringValue(tpl.IconTaskId.String())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}

func (d *releaseEnvTemplateDataSource) readByID(ctx context.Context, projectID, rawID string) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	id, err := uuid.Parse(rawID)
	if err != nil {
		return nil, fmt.Errorf("template id %q is not a UUID: %w", rawID, err)
	}
	tpl, err := d.client.ReleaseEnvTemplateClient.GetTemplate(ctx, releaseenvtemplate.GetTemplateArgs{Project: &projectID, TemplateID: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, fmt.Errorf("release environment template %s not found in project %s", id, projectID)
		}
		return nil, fmt.Errorf("reading release environment template %s: %w", id, err)
	}
	return tpl, nil
}

func (d *releaseEnvTemplateDataSource) readByName(ctx context.Context, projectID, name string) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	list, err := d.client.ReleaseEnvTemplateClient.ListTemplates(ctx, releaseenvtemplate.ListTemplatesArgs{Project: &projectID})
	if err != nil {
		return nil, fmt.Errorf("listing release environment templates of project %s: %w", projectID, err)
	}
	var matches []releaseapi.ReleaseDefinitionEnvironmentTemplate
	if list != nil {
		for _, t := range *list {
			if t.Name != nil && *t.Name == name && (t.IsDeleted == nil || !*t.IsDeleted) {
				matches = append(matches, t)
			}
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no release environment template named %q in project %s", name, projectID)
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d release environment templates are named %q in project %s; look it up by id", len(matches), name, projectID)
	}
}
