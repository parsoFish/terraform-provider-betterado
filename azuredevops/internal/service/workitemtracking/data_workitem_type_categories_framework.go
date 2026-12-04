package workitemtracking

// data_workitem_type_categories_framework.go — terraform-plugin-framework
// implementation of the betterado_workitem_type_categories data source (every
// work item type category of a project).

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*WorkItemTypeCategoriesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTypeCategoriesDataSource)(nil)
)

// WorkItemTypeCategoriesDataSource is the data source for betterado_workitem_type_categories.
type WorkItemTypeCategoriesDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypeCategoriesDataSource returns the work item type categories data source.
func NewWorkItemTypeCategoriesDataSource() datasource.DataSource {
	return &WorkItemTypeCategoriesDataSource{}
}

type workItemTypeCategoriesDSModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Categories types.List   `tfsdk:"categories"`
}

type workItemTypeCategoryDSItem struct {
	Name                types.String `tfsdk:"name"`
	ReferenceName       types.String `tfsdk:"reference_name"`
	DefaultWorkItemType types.String `tfsdk:"default_work_item_type"`
	WorkItemTypes       types.List   `tfsdk:"work_item_types"`
}

var workItemTypeCategoryDSItemTypes = map[string]attr.Type{
	"name":                   types.StringType,
	"reference_name":         types.StringType,
	"default_work_item_type": types.StringType,
	"work_item_types":        types.ListType{ElemType: types.StringType},
}

// workItemTypeCategoryDSFlatten converts one category to its model item.
func workItemTypeCategoryDSFlatten(ctx context.Context, c workitemtracking.WorkItemTypeCategory) (workItemTypeCategoryDSItem, diag.Diagnostics) {
	names := []string{}
	if c.WorkItemTypes != nil {
		for _, ref := range *c.WorkItemTypes {
			if ref.Name != nil {
				names = append(names, *ref.Name)
			}
		}
	}
	list, diags := witTypeDSStringList(ctx, &names)
	item := workItemTypeCategoryDSItem{
		Name:                witTypeDSString(c.Name),
		ReferenceName:       witTypeDSString(c.ReferenceName),
		DefaultWorkItemType: types.StringValue(""),
		WorkItemTypes:       list,
	}
	if c.DefaultWorkItemType != nil {
		item.DefaultWorkItemType = witTypeDSString(c.DefaultWorkItemType.Name)
	}
	return item, diags
}

func (d *WorkItemTypeCategoriesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_type_categories"
}

func (d *WorkItemTypeCategoriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the work item type categories of a project (for example the Bug, Epic and Requirement categories) with the work item types in each.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, the project ID or name as configured.",
			},
			"project_id": witTypeDSProjectAttribute(),
			"categories": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The work item type categories of the project, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":                   schema.StringAttribute{Computed: true, Description: "The name of the category."},
						"reference_name":         schema.StringAttribute{Computed: true, Description: "The reference name of the category, for example `Microsoft.BugCategory`."},
						"default_work_item_type": schema.StringAttribute{Computed: true, Description: "The name of the default work item type of the category."},
						"work_item_types":        schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The names of the work item types in the category."},
					},
				},
			},
		},
	}
}

func (d *WorkItemTypeCategoriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witTypeDSConfigure(req, resp)
}

func (d *WorkItemTypeCategoriesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_type_categories data source Read: provider client not configured")
		return
	}

	var model workItemTypeCategoriesDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	found, err := d.client.WorkItemTrackingClient.GetWorkItemTypeCategories(ctx, workitemtracking.GetWorkItemTypeCategoriesArgs{Project: &project})
	if err != nil {
		witTypeDSReadError(&resp.Diagnostics, "betterado_workitem_type_categories", "work item type categories of project "+project, err)
		return
	}

	items := []workItemTypeCategoryDSItem{}
	if found != nil {
		for _, c := range *found {
			item, diags := workItemTypeCategoryDSFlatten(ctx, c)
			resp.Diagnostics.Append(diags...)
			items = append(items, item)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	list, diags := witTypeDSObjectList(ctx, workItemTypeCategoryDSItemTypes, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(project)
	model.Categories = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
