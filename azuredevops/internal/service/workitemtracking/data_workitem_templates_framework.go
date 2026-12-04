package workitemtracking

// data_workitem_templates_framework.go — terraform-plugin-framework
// implementation of the betterado_workitem_templates data source: the work
// item templates of a team.

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &WorkItemTemplatesDataSource{}
	_ datasource.DataSourceWithConfigure = &WorkItemTemplatesDataSource{}
)

// WorkItemTemplatesDataSource is the data source for betterado_workitem_templates.
type WorkItemTemplatesDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTemplatesDataSource returns the work item templates data source.
func NewWorkItemTemplatesDataSource() datasource.DataSource {
	return &WorkItemTemplatesDataSource{}
}

type workItemTemplatesModel struct {
	ID               types.String                     `tfsdk:"id"`
	ProjectID        types.String                     `tfsdk:"project_id"`
	TeamID           types.String                     `tfsdk:"team_id"`
	WorkItemTypeName types.String                     `tfsdk:"work_item_type_name"`
	Templates        []workItemTemplatesTemplateModel `tfsdk:"templates"`
}

type workItemTemplatesTemplateModel struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Description      types.String `tfsdk:"description"`
	WorkItemTypeName types.String `tfsdk:"work_item_type_name"`
	URL              types.String `tfsdk:"url"`
}

func (d *WorkItemTemplatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_templates"
}

func (d *WorkItemTemplatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the work item templates of a team.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, `<project_id>/<team_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace")},
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the team.",
				Validators:  []validator.String{stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace")},
			},
			"work_item_type_name": schema.StringAttribute{
				Optional:    true,
				Description: "Return only the templates of this work item type, for example `Task`.",
				Validators:  []validator.String{stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace")},
			},
			"templates": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The templates of the team, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the template.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the template.",
						},
						"description": schema.StringAttribute{
							Computed:    true,
							Description: "The description of the template.",
						},
						"work_item_type_name": schema.StringAttribute{
							Computed:    true,
							Description: "The work item type the template applies to.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "The REST URL of the template.",
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemTemplatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witCatalogClient(req, resp)
}

func (d *WorkItemTemplatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_templates data source Read: provider client not configured")
		return
	}

	var model workItemTemplatesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := strings.TrimSpace(model.ProjectID.ValueString())
	team := strings.TrimSpace(model.TeamID.ValueString())
	args := workitemtracking.GetTemplatesArgs{Project: &project, Team: &team}
	if !model.WorkItemTypeName.IsNull() {
		typeName := strings.TrimSpace(model.WorkItemTypeName.ValueString())
		args.Workitemtypename = &typeName
	}

	templates, err := d.client.WorkItemTrackingClient.GetTemplates(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing work item templates of team %q in project %q: %+v", team, project, err))
		return
	}

	model.ID = types.StringValue(project + "/" + team)
	model.Templates = []workItemTemplatesTemplateModel{}
	if templates != nil {
		for _, template := range *templates {
			flat := workItemTemplatesTemplateModel{
				ID:               types.StringNull(),
				Name:             witCatalogString(template.Name),
				Description:      witCatalogString(template.Description),
				WorkItemTypeName: witCatalogString(template.WorkItemTypeName),
				URL:              witCatalogString(template.Url),
			}
			if template.Id != nil {
				flat.ID = types.StringValue(template.Id.String())
			}
			model.Templates = append(model.Templates, flat)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
