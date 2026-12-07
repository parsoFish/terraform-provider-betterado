package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

// Ensure interface compliance.
var _ datasource.DataSourceWithConfigure = &releaseDefinitionEnvironmentTemplatesDataSource{}

// releaseDefinitionEnvironmentTemplatesDataSource is the data source for
// betterado_release_definition_environment_templates.
type releaseDefinitionEnvironmentTemplatesDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDefinitionEnvironmentTemplatesDataSource returns the
// betterado_release_definition_environment_templates data source.
func NewReleaseDefinitionEnvironmentTemplatesDataSource() datasource.DataSource {
	return &releaseDefinitionEnvironmentTemplatesDataSource{}
}

type releaseEnvironmentTemplatesItemModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Category    types.String `tfsdk:"category"`
	CanDelete   types.Bool   `tfsdk:"can_delete"`
	IsDeleted   types.Bool   `tfsdk:"is_deleted"`
	IconTaskID  types.String `tfsdk:"icon_task_id"`
	IconURI     types.String `tfsdk:"icon_uri"`
}

type releaseEnvironmentTemplatesDataModel struct {
	ID             types.String                           `tfsdk:"id"`
	ProjectID      types.String                           `tfsdk:"project_id"`
	IncludeDeleted types.Bool                             `tfsdk:"include_deleted"`
	Templates      []releaseEnvironmentTemplatesItemModel `tfsdk:"templates"`
}

func (d *releaseDefinitionEnvironmentTemplatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition_environment_templates"
}

func (d *releaseDefinitionEnvironmentTemplatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the release stage (environment) templates of a project: the built-in ones and the project's own. " +
			"The list does not carry each template's stage definition.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source (the project ID).",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"include_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "Also return the project's deleted custom templates; the built-in templates are always returned. Defaults to false.",
			},
			"templates": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The templates, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{Computed: true, Description: "The template ID (a GUID)."},
						"name":         schema.StringAttribute{Computed: true, Description: "The template name."},
						"description":  schema.StringAttribute{Computed: true, Description: "The template description."},
						"category":     schema.StringAttribute{Computed: true, Description: "The template category, for example Deployment."},
						"can_delete":   schema.BoolAttribute{Computed: true, Description: "Whether the template can be deleted (built-in templates cannot)."},
						"is_deleted":   schema.BoolAttribute{Computed: true, Description: "Whether the template is deleted."},
						"icon_task_id": schema.StringAttribute{Computed: true, Description: "The ID of the task whose icon the template shows."},
						"icon_uri":     schema.StringAttribute{Computed: true, Description: "The icon URL of the template."},
					},
				},
			},
		},
	}
}

func (d *releaseDefinitionEnvironmentTemplatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseReadsConfigureClient(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseDefinitionEnvironmentTemplatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseReadsClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition_environment_templates data source Read: provider client not configured")
		return
	}

	var model releaseEnvironmentTemplatesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	args := releasereads.ListEnvironmentTemplatesArgs{Project: &projectID}
	if !model.IncludeDeleted.IsNull() {
		v := model.IncludeDeleted.ValueBool()
		args.IsDeleted = &v
	}

	templates, err := d.client.ReleaseReadsClient.ListEnvironmentTemplates(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing release environment templates (project: %s): %+v", projectID, err))
		return
	}

	model.ID = releaseReadsStringValue(projectID)
	model.Templates = flattenReleaseEnvironmentTemplates(templates)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenReleaseEnvironmentTemplates(in *[]releaseapi.ReleaseDefinitionEnvironmentTemplate) []releaseEnvironmentTemplatesItemModel {
	out := make([]releaseEnvironmentTemplatesItemModel, 0)
	if in == nil {
		return out
	}
	for _, t := range *in {
		item := releaseEnvironmentTemplatesItemModel{
			Name:        releaseReadsStringPtr(t.Name),
			Description: releaseReadsStringPtr(t.Description),
			Category:    releaseReadsStringPtr(t.Category),
			CanDelete:   releaseReadsBoolPtr(t.CanDelete),
			IsDeleted:   releaseReadsBoolPtr(t.IsDeleted),
			IconURI:     releaseReadsStringPtr(t.IconUri),
			ID:          types.StringNull(),
			IconTaskID:  types.StringNull(),
		}
		if t.Id != nil {
			item.ID = types.StringValue(t.Id.String())
		}
		if t.IconTaskId != nil {
			item.IconTaskID = types.StringValue(t.IconTaskId.String())
		}
		out = append(out, item)
	}
	return out
}
