package workitemtracking

// data_workitem_type_category_framework.go — terraform-plugin-framework
// implementation of the betterado_workitem_type_category data source (one work
// item type category of a project).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*WorkItemTypeCategoryDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTypeCategoryDataSource)(nil)
)

// WorkItemTypeCategoryDataSource is the data source for betterado_workitem_type_category.
type WorkItemTypeCategoryDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypeCategoryDataSource returns the work item type category data source.
func NewWorkItemTypeCategoryDataSource() datasource.DataSource {
	return &WorkItemTypeCategoryDataSource{}
}

type workItemTypeCategoryDSModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ReferenceName       types.String `tfsdk:"reference_name"`
	Name                types.String `tfsdk:"name"`
	DefaultWorkItemType types.String `tfsdk:"default_work_item_type"`
	WorkItemTypes       types.List   `tfsdk:"work_item_types"`
}

func (d *WorkItemTypeCategoryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_type_category"
}

func (d *WorkItemTypeCategoryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one work item type category of a project: its default work item type and the work item types in it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, `<project_id>/<reference_name>` as configured.",
			},
			"project_id":     witTypeDSProjectAttribute(),
			"reference_name": witTypeDSRequiredText("The reference name of the category, for example `Microsoft.RequirementCategory`."),
			"name":           schema.StringAttribute{Computed: true, Description: "The name of the category."},
			"default_work_item_type": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the default work item type of the category.",
			},
			"work_item_types": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The names of the work item types in the category.",
			},
		},
	}
}

func (d *WorkItemTypeCategoryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witTypeDSConfigure(req, resp)
}

func (d *WorkItemTypeCategoryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_type_category data source Read: provider client not configured")
		return
	}

	var model workItemTypeCategoryDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	category := model.ReferenceName.ValueString()
	found, err := d.client.WorkItemTrackingClient.GetWorkItemTypeCategory(ctx, workitemtracking.GetWorkItemTypeCategoryArgs{
		Project:  &project,
		Category: &category,
	})
	if err != nil {
		witTypeDSReadError(&resp.Diagnostics, "betterado_workitem_type_category", fmt.Sprintf("work item type category %q of project %s", category, project), err)
		return
	}
	if found == nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("betterado_workitem_type_category: the service returned no category %q for project %s", category, project))
		return
	}

	item, diags := workItemTypeCategoryDSFlatten(ctx, *found)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(project + "/" + category)
	model.Name = item.Name
	model.DefaultWorkItemType = item.DefaultWorkItemType
	model.WorkItemTypes = item.WorkItemTypes
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
