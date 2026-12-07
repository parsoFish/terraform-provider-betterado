package locationlookup

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdklocation "github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ResourceAreaDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ResourceAreaDataSource)(nil)
)

// ResourceAreaDataSource is the data source for betterado_resource_area: one
// resource area of the location service, looked up by its id.
type ResourceAreaDataSource struct {
	client *client.AggregatedClient
}

// NewResourceAreaDataSource returns the betterado_resource_area data source.
func NewResourceAreaDataSource() datasource.DataSource {
	return &ResourceAreaDataSource{}
}

// resourceAreaLookupModel is the Terraform state model of the data source.
type resourceAreaLookupModel struct {
	ID          types.String `tfsdk:"id"`
	AreaID      types.String `tfsdk:"area_id"`
	HostID      types.String `tfsdk:"host_id"`
	Name        types.String `tfsdk:"name"`
	LocationURL types.String `tfsdk:"location_url"`
}

func (d *ResourceAreaDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource_area"
}

func (d *ResourceAreaDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up one resource area of the Azure DevOps location service by its id, so a configuration can resolve the base URL of the service host that serves the area.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id (UUID) of the resource area; equal to `area_id`.",
			},
			"area_id": schema.StringAttribute{
				Required:    true,
				Description: "The id (UUID) of the resource area to look up.",
				Validators:  []validator.String{locationLookupUUIDValidator{}},
			},
			"host_id": schema.StringAttribute{
				Optional: true,
				Description: "Resolve the area for the host with this id (UUID) instead of the organisation. " +
					"The service only answers it for an enterprise-level host and refuses it (host type mismatch) when it is sent to an organisation.",
				Validators: []validator.String{locationLookupUUIDValidator{}},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the resource area.",
			},
			"location_url": schema.StringAttribute{
				Computed:    true,
				Description: "The base URL of the service host that serves the resource area.",
			},
		},
	}
}

func (d *ResourceAreaDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := locationLookupConfigureClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if agg != nil {
		d.client = agg
	}
}

func (d *ResourceAreaDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.LocationClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_resource_area data source Read: provider client not configured")
		return
	}

	var model resourceAreaLookupModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	areaID, err := uuid.Parse(model.AreaID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("area_id"), "Invalid area_id", err.Error())
		return
	}

	var area *sdklocation.ResourceAreaInfo
	if !model.HostID.IsNull() && !model.HostID.IsUnknown() {
		hostID, parseErr := uuid.Parse(model.HostID.ValueString())
		if parseErr != nil {
			resp.Diagnostics.AddAttributeError(path.Root("host_id"), "Invalid host_id", parseErr.Error())
			return
		}
		area, err = d.client.LocationClient.GetResourceAreaByHost(ctx, sdklocation.GetResourceAreaByHostArgs{AreaId: &areaID, HostId: &hostID})
	} else {
		area, err = d.client.LocationClient.GetResourceArea(ctx, sdklocation.GetResourceAreaArgs{AreaId: &areaID})
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading resource area %s", areaID), err.Error())
		return
	}
	// The service answers 200 with a JSON null for an area it does not know.
	if area == nil || area.Id == nil {
		resp.Diagnostics.AddAttributeError(path.Root("area_id"), "Resource area not found", fmt.Sprintf("the location service knows no resource area with id %s", areaID))
		return
	}

	model.ID = locationLookupUUID(area.Id)
	model.Name = locationLookupString(area.Name)
	model.LocationURL = locationLookupString(area.LocationUrl)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
