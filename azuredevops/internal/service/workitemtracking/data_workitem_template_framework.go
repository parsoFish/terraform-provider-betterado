package workitemtracking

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*WorkItemTemplateDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTemplateDataSource)(nil)
)

// WorkItemTemplateDataSource is the framework implementation of the betterado_workitem_template data source.
type WorkItemTemplateDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTemplateDataSource returns a new datasource.DataSource for betterado_workitem_template.
func NewWorkItemTemplateDataSource() datasource.DataSource {
	return &WorkItemTemplateDataSource{}
}

// workItemTemplateDataModel is the model of the betterado_workitem_template data source.
type workItemTemplateDataModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	TeamID           types.String `tfsdk:"team_id"`
	Name             types.String `tfsdk:"name"`
	Description      types.String `tfsdk:"description"`
	WorkItemTypeName types.String `tfsdk:"work_item_type_name"`
	Fields           types.Map    `tfsdk:"fields"`
}

func (d *WorkItemTemplateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_template"
}

func (d *WorkItemTemplateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidators := []validator.String{stringvalidator.RegexMatches(witMiscUUIDRegexp, witMiscUUIDMessage)}
	resp.Schema = schema.Schema{
		Description: "Reads a work item template of an Azure DevOps team by ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the template.",
				Validators:  uuidValidators,
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the team belongs to.",
				Validators:  uuidValidators,
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the team the template belongs to.",
				Validators:  uuidValidators,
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
				Description: "The name of the work item type the template applies to.",
			},
			"fields": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The default value of each field, keyed by field reference name.",
			},
		},
	}
}

func (d *WorkItemTemplateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := witMiscClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *WorkItemTemplateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_template data source Read: provider client not configured")
		return
	}
	var model workItemTemplateDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("id"), "Invalid template ID", err.Error())
		return
	}
	project, team := model.ProjectID.ValueString(), model.TeamID.ValueString()
	t, err := d.client.WorkItemTrackingClient.GetTemplate(ctx, workitemtracking.GetTemplateArgs{
		Project:    &project,
		Team:       &team,
		TemplateId: &id,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading work item template", fmt.Sprintf("GetTemplate(%s): %v", id, err))
		return
	}
	f, diags := witTemplateFlatten(t, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(t.Id.String())
	model.Name = f.Name
	model.Description = f.Description
	model.WorkItemTypeName = f.WorkItemTypeName
	model.Fields = f.Fields
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
