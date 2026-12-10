package location

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ datasource.DataSource              = (*ResourceAreasDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ResourceAreasDataSource)(nil)
)

// ResourceAreasDataSource is the terraform-plugin-framework implementation of
// the betterado_resource_areas data source.
type ResourceAreasDataSource struct {
	client *client.AggregatedClient
}

// NewResourceAreasDataSource returns a new datasource.DataSource for betterado_resource_areas.
func NewResourceAreasDataSource() datasource.DataSource {
	return &ResourceAreasDataSource{}
}

// resourceAreaItemModel is one resource area.
type resourceAreaItemModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	LocationURL types.String `tfsdk:"location_url"`
}

// resourceAreasDataModel is the Terraform state model of the data source.
type resourceAreasDataModel struct {
	ID               types.String            `tfsdk:"id"`
	Host             types.String            `tfsdk:"host"`
	OrganizationName types.String            `tfsdk:"organization_name"`
	EnterpriseName   types.String            `tfsdk:"enterprise_name"`
	HostID           types.String            `tfsdk:"host_id"`
	Areas            []resourceAreaItemModel `tfsdk:"areas"`
}

func (d *ResourceAreasDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_resource_areas"
}

func (d *ResourceAreasDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the resource areas of the Azure DevOps location service: for each area its id, name and the base URL of the service host that serves it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the list, derived from the host and the filters.",
			},
			"host": schema.StringAttribute{
				Optional: true,
				Description: "The service host of the organisation whose resource area list is read: one of " +
					strings.Join(client.LocationServiceHosts, ", ") + ". The lists differ between hosts. Defaults to `" + client.LocationOrgHost + "`, the organisation host (dev.azure.com).",
				Validators: []validator.String{stringvalidator.OneOf(client.LocationServiceHosts...)},
			},
			"organization_name": schema.StringAttribute{
				Optional:    true,
				Description: "Filter the list by organization name. The service only honours it on an enterprise-level host and refuses it on an organisation host.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("host_id")),
				},
			},
			"enterprise_name": schema.StringAttribute{
				Optional:    true,
				Description: "Filter the list by enterprise name. The service only honours it on an enterprise-level host and refuses it on an organisation host.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("host_id")),
				},
			},
			"host_id": schema.StringAttribute{
				Optional:    true,
				Description: "Filter the list by host id (a UUID). The service refuses it on a host that is not the one the id names.",
				Validators: []validator.String{
					resourceAreasUUIDValidator{},
					stringvalidator.ConflictsWith(path.MatchRoot("organization_name"), path.MatchRoot("enterprise_name")),
				},
			},
			"areas": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The resource areas, sorted by name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The id (UUID) of the resource area.",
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
				},
			},
		},
	}
}

func (d *ResourceAreasDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ResourceAreasDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.LocationHostClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_resource_areas data source Read: provider client not configured")
		return
	}

	var model resourceAreasDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	host := client.LocationOrgHost
	if !model.Host.IsNull() && !model.Host.IsUnknown() && model.Host.ValueString() != "" {
		host = model.Host.ValueString()
	}
	locationClient, err := d.client.LocationHostClient(ctx, host)
	if err != nil {
		resp.Diagnostics.AddError("Error preparing the location client", err.Error())
		return
	}

	var areas *[]sdklocation.ResourceAreaInfo
	if hostID := model.HostID.ValueString(); hostID != "" {
		parsed, parseErr := uuid.Parse(hostID)
		if parseErr != nil {
			resp.Diagnostics.AddAttributeError(path.Root("host_id"), "Invalid host_id", parseErr.Error())
			return
		}
		areas, err = locationClient.GetResourceAreasByHost(ctx, sdklocation.GetResourceAreasByHostArgs{HostId: &parsed})
	} else {
		areas, err = locationClient.GetResourceAreas(ctx, sdklocation.GetResourceAreasArgs{
			EnterpriseName:   resourceAreasStringPtr(model.EnterpriseName),
			OrganizationName: resourceAreasStringPtr(model.OrganizationName),
		})
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading resource areas from the %q host", host), err.Error())
		return
	}

	model.ID = types.StringValue(resourceAreasID(host, model))
	model.Areas = resourceAreasFlatten(areas)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// resourceAreasStringPtr returns a pointer to a set, non-empty string; nil otherwise.
func resourceAreasStringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil
	}
	s := v.ValueString()
	return &s
}

// resourceAreasID builds the identifier of the list from the host and the filters.
func resourceAreasID(host string, model resourceAreasDataModel) string {
	id := "resource-areas/" + host
	for _, f := range []struct{ key, val string }{
		{"organization_name", model.OrganizationName.ValueString()},
		{"enterprise_name", model.EnterpriseName.ValueString()},
		{"host_id", model.HostID.ValueString()},
	} {
		if f.val != "" {
			id += "/" + f.key + "=" + f.val
		}
	}
	return id
}

// resourceAreasFlatten maps the API list to the state model, sorted by name
// (then id) so the order is stable between reads; a nil list is an empty one.
func resourceAreasFlatten(areas *[]sdklocation.ResourceAreaInfo) []resourceAreaItemModel {
	out := make([]resourceAreaItemModel, 0)
	if areas == nil {
		return out
	}
	for _, a := range *areas {
		item := resourceAreaItemModel{
			ID:          types.StringNull(),
			Name:        types.StringPointerValue(a.Name),
			LocationURL: types.StringPointerValue(a.LocationUrl),
		}
		if a.Id != nil {
			item.ID = types.StringValue(a.Id.String())
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name.ValueString() != out[j].Name.ValueString() {
			return out[i].Name.ValueString() < out[j].Name.ValueString()
		}
		return out[i].ID.ValueString() < out[j].ID.ValueString()
	})
	return out
}

// resourceAreasUUIDValidator rejects a string that is not a UUID, and the empty UUID.
type resourceAreasUUIDValidator struct{}

func (resourceAreasUUIDValidator) Description(context.Context) string {
	return "value must be a UUID other than the empty UUID"
}

func (v resourceAreasUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (resourceAreasUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	parsed, err := uuid.Parse(req.ConfigValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID", fmt.Sprintf("%q is not a valid UUID: %s", req.ConfigValue.ValueString(), err))
		return
	}
	if parsed == uuid.Nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID", "the service refuses the empty UUID as a host id")
	}
}
