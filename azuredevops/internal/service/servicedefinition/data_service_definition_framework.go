package servicedefinition

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*serviceDefinitionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*serviceDefinitionDataSource)(nil)
)

type serviceDefinitionDataSource struct {
	client *client.AggregatedClient
}

// NewServiceDefinitionDataSource returns the betterado_service_definition data source.
func NewServiceDefinitionDataSource() datasource.DataSource {
	return &serviceDefinitionDataSource{}
}

func (d *serviceDefinitionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_definition"
}

func serviceDefinitionDataString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func (d *serviceDefinitionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one service definition of the organization's location service by service type and identifier.",
		Attributes: map[string]schema.Attribute{
			"id": serviceDefinitionDataString("The id, `<service_type>/<identifier>`."),
			"service_type": schema.StringAttribute{
				Required:    true,
				Description: "The service type of the definition.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceDefinitionTypePattern, "must not be empty, contain `/` or contain white space"),
				},
			},
			"identifier": schema.StringAttribute{
				Required:    true,
				Description: "The identifier (a UUID) of the definition.",
				Validators:  serviceDefinitionUUIDValidator(),
			},
			"preview_fault_in": schema.BoolAttribute{
				Optional: true,
				Description: "Ask the service to calculate, but not persist, a host instance mapping for the " +
					"definition (`previewFaultIn`).",
			},
			"display_name":        serviceDefinitionDataString("The display name of the definition."),
			"description":         serviceDefinitionDataString("The description of the definition."),
			"relative_path":       serviceDefinitionDataString("The path of the service, relative to what `relative_to_setting` names."),
			"relative_to_setting": serviceDefinitionDataString("What `relative_path` is relative to."),
			"tool_id":             serviceDefinitionDataString("The id of the tool the service belongs to."),
			"parent_service_type": serviceDefinitionDataString("The service type of the parent definition."),
			"parent_identifier":   serviceDefinitionDataString("The identifier of the parent definition."),
			"service_owner":       serviceDefinitionDataString("The id of the service that owns the definition."),
			"status":              serviceDefinitionDataString("The status of the definition, when the service reports one."),
			"inherit_level":       serviceDefinitionDataString("How far the definition is inherited, when the service reports it."),
			"location_mappings": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Where the service answers, one entry per access mapping.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"access_mapping_moniker": serviceDefinitionDataString("The moniker of the access mapping."),
						"location":               serviceDefinitionDataString("The location the service answers on under that access mapping."),
					},
				},
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Properties of the definition. A value that is not a string is held as its JSON text.",
			},
			"min_version":      serviceDefinitionDataString("The minimum API version the resource supports, when the service reports one."),
			"max_version":      serviceDefinitionDataString("The maximum API version the resource supports, when the service reports one."),
			"released_version": serviceDefinitionDataString("The latest released API version of the resource, when the service reports one."),
			"resource_version": schema.Int64Attribute{
				Computed:    true,
				Description: "The current resource version of the definition, when the service reports one.",
			},
		},
	}
}

func (d *serviceDefinitionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *serviceDefinitionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config serviceDefinitionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	identifier, err := uuid.Parse(config.Identifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the service definition", fmt.Sprintf("identifier %q is not a UUID: %s", config.Identifier.ValueString(), err))
		return
	}
	def, err := serviceDefinitionGet(ctx, d.client, config.ServiceType.ValueString(), identifier, config.PreviewFaultIn)
	if err != nil {
		resp.Diagnostics.AddError("Reading the service definition", err.Error())
		return
	}
	if def == nil {
		resp.Diagnostics.AddError("Service definition not found",
			fmt.Sprintf("No service definition %s.", serviceDefinitionIDOf(config.ServiceType.ValueString(), identifier.String())))
		return
	}
	// Status and inherit_level are never echoed by the service: there is no
	// configuration to hold, so they stay null.
	config.Status, config.InheritLevel = types.StringNull(), types.StringNull()
	state, diags := serviceDefinitionFlatten(ctx, def, config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A data source reports "none" as an empty collection, not as null.
	if state.LocationMappings.IsNull() {
		state.LocationMappings = types.ListValueMust(serviceDefinitionMappingType, []attr.Value{})
	}
	if state.Properties.IsNull() {
		state.Properties = types.MapValueMust(types.StringType, map[string]attr.Value{})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
