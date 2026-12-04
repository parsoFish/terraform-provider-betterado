package workitemtracking

// data_workitem_icons_framework.go — terraform-plugin-framework implementation
// of the betterado_workitem_icons data source: the catalogue of icons a work
// item type can use.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &WorkItemIconsDataSource{}
	_ datasource.DataSourceWithConfigure = &WorkItemIconsDataSource{}
)

// WorkItemIconsDataSource is the data source for betterado_workitem_icons.
type WorkItemIconsDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemIconsDataSource returns the work item icons data source.
func NewWorkItemIconsDataSource() datasource.DataSource {
	return &WorkItemIconsDataSource{}
}

type workItemIconsModel struct {
	ID    types.String             `tfsdk:"id"`
	Name  types.String             `tfsdk:"name"`
	Icons []workItemIconsIconModel `tfsdk:"icons"`
}

type workItemIconsIconModel struct {
	ID  types.String `tfsdk:"id"`
	URL types.String `tfsdk:"url"`
}

func (d *WorkItemIconsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_icons"
}

func (d *WorkItemIconsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the catalogue of work item icons of the organization, or one icon by name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the icon name when `name` is set, `all` otherwise.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Name of one icon, for example `icon_clipboard`. When set, `icons` holds only that icon.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"icons": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The icons, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The identifier of the icon, for example `icon_clipboard`.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "The REST URL of the icon.",
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemIconsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witCatalogClient(req, resp)
}

func (d *WorkItemIconsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_icons data source Read: provider client not configured")
		return
	}

	var model workItemIconsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var icons []workitemtracking.WorkItemIcon
	if name := model.Name.ValueString(); !model.Name.IsNull() {
		icon, err := d.client.WorkItemTrackingClient.GetWorkItemIconJson(d.client.Ctx, workitemtracking.GetWorkItemIconJsonArgs{Icon: &name})
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading work item icon %q: %+v", name, err))
			return
		}
		if icon == nil {
			resp.Diagnostics.AddError("Work item icon not found", fmt.Sprintf("the service returned no icon %q", name))
			return
		}
		icons = []workitemtracking.WorkItemIcon{*icon}
		model.ID = types.StringValue(name)
	} else {
		list, err := d.client.WorkItemTrackingClient.GetWorkItemIcons(d.client.Ctx, workitemtracking.GetWorkItemIconsArgs{})
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing work item icons: %+v", err))
			return
		}
		if list != nil {
			icons = *list
		}
		model.ID = types.StringValue("all")
	}

	model.Icons = make([]workItemIconsIconModel, 0, len(icons))
	for _, icon := range icons {
		model.Icons = append(model.Icons, workItemIconsIconModel{
			ID:  witCatalogString(icon.Id),
			URL: witCatalogString(icon.Url),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
