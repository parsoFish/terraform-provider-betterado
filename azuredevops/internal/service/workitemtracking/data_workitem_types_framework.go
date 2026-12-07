package workitemtracking

// data_workitem_types_framework.go — terraform-plugin-framework implementation
// of the betterado_workitem_types data source (every work item type of a
// project, the project-level definition).

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*WorkItemTypesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTypesDataSource)(nil)
)

// WorkItemTypesDataSource is the data source for betterado_workitem_types.
type WorkItemTypesDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypesDataSource returns the project work item types data source.
func NewWorkItemTypesDataSource() datasource.DataSource {
	return &WorkItemTypesDataSource{}
}

type workItemTypesDSModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	WorkItemTypes types.List   `tfsdk:"work_item_types"`
}

type workItemTypesDSItem struct {
	Name          types.String `tfsdk:"name"`
	ReferenceName types.String `tfsdk:"reference_name"`
	Description   types.String `tfsdk:"description"`
	Color         types.String `tfsdk:"color"`
	IconID        types.String `tfsdk:"icon_id"`
	IconURL       types.String `tfsdk:"icon_url"`
	IsDisabled    types.Bool   `tfsdk:"is_disabled"`
	XMLForm       types.String `tfsdk:"xml_form"`
}

var workItemTypesDSItemTypes = map[string]attr.Type{
	"name":           types.StringType,
	"reference_name": types.StringType,
	"description":    types.StringType,
	"color":          types.StringType,
	"icon_id":        types.StringType,
	"icon_url":       types.StringType,
	"is_disabled":    types.BoolType,
	"xml_form":       types.StringType,
}

func (d *WorkItemTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_types"
}

func (d *WorkItemTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the work item types of a project (the project-level definition: name, reference name, colour, icon and form layout).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, the project ID or name as configured.",
			},
			"project_id": witTypeDSProjectAttribute(),
			"work_item_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The work item types of the project, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":           schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
						"reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the work item type, for example `Microsoft.VSTS.WorkItemTypes.Bug`."},
						"description":    schema.StringAttribute{Computed: true, Description: "The description of the work item type."},
						"color":          schema.StringAttribute{Computed: true, Description: "The colour of the work item type as a hexadecimal code."},
						"icon_id":        schema.StringAttribute{Computed: true, Description: "The identifier of the work item type icon, for example `icon_insect`."},
						"icon_url":       schema.StringAttribute{Computed: true, Description: "The URL of the work item type icon."},
						"is_disabled":    schema.BoolAttribute{Computed: true, Description: "Whether the work item type is disabled."},
						"xml_form":       schema.StringAttribute{Computed: true, Description: "The XML form layout of the work item type."},
					},
				},
			},
		},
	}
}

func (d *WorkItemTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witTypeDSConfigure(req, resp)
}

func (d *WorkItemTypesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_types data source Read: provider client not configured")
		return
	}

	var model workItemTypesDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	found, err := d.client.WorkItemTrackingClient.GetWorkItemTypes(ctx, workitemtracking.GetWorkItemTypesArgs{Project: &project})
	if err != nil {
		witTypeDSReadError(&resp.Diagnostics, "betterado_workitem_types", "work item types of project "+project, err)
		return
	}

	items := []workItemTypesDSItem{}
	if found != nil {
		for _, wit := range *found {
			item := workItemTypesDSItem{
				Name:          witTypeDSString(wit.Name),
				ReferenceName: witTypeDSString(wit.ReferenceName),
				Description:   witTypeDSString(wit.Description),
				Color:         witTypeDSString(wit.Color),
				IconID:        types.StringValue(""),
				IconURL:       types.StringValue(""),
				IsDisabled:    witTypeDSBool(wit.IsDisabled),
				XMLForm:       witTypeDSString(wit.XmlForm),
			}
			if wit.Icon != nil {
				item.IconID = witTypeDSString(wit.Icon.Id)
				item.IconURL = witTypeDSString(wit.Icon.Url)
			}
			items = append(items, item)
		}
	}

	list, diags := witTypeDSObjectList(ctx, workItemTypesDSItemTypes, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(project)
	model.WorkItemTypes = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
