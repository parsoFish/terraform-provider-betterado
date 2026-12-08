package location

// datasource_service_definition_framework.go — terraform-plugin-framework
// implementation of the betterado_location_service_definition data source: one
// entry of the organisation's service definition registry, by service type and
// identifier.

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*ServiceDefinitionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ServiceDefinitionDataSource)(nil)
)

// ServiceDefinitionDataSource is the data source for betterado_location_service_definition.
type ServiceDefinitionDataSource struct {
	client *client.AggregatedClient
}

// NewServiceDefinitionDataSource returns the service definition data source.
func NewServiceDefinitionDataSource() datasource.DataSource {
	return &ServiceDefinitionDataSource{}
}

func (d *ServiceDefinitionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_location_service_definition"
}

func (d *ServiceDefinitionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := serviceDefinitionDSItemAttributes()
	attributes["service_type"] = schema.StringAttribute{
		Required:    true,
		Description: "The type of the service.",
		Validators:  []validator.String{serviceDefinitionServiceTypeValidator()},
	}
	attributes["identifier"] = schema.StringAttribute{
		Required:    true,
		Description: "The UUID of the definition.",
		Validators:  []validator.String{serviceDefinitionUUIDValidator{}},
	}
	attributes["preview_fault_in"] = schema.BoolAttribute{
		Optional: true,
		Description: "Ask the service to calculate, but not persist, a host instance mapping for the " +
			"definition (`previewFaultIn`).",
	}
	attributes["status"] = serviceDefinitionDSString("The status of the definition. The service does not return it, so it is always empty.")
	attributes["inherit_level"] = serviceDefinitionDSString("The level down to which the definition is inherited. The service does not return it, so it is always empty.")
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one entry of the organisation's service definition registry (the location service) by service type and identifier. " +
			"Use the `betterado_location_service_definitions` data source to list or search the registry.",
		Attributes: attributes,
	}
}

func (d *ServiceDefinitionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := serviceDefinitionConfigureClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *ServiceDefinitionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.LocationClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_location_service_definition data source Read: provider client not configured")
		return
	}
	var config serviceDefinitionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	serviceType := config.ServiceType.ValueString()
	identifier, err := uuid.Parse(config.Identifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("identifier"), "Invalid identifier", err.Error())
		return
	}
	def, found, err := serviceDefinitionGet(ctx, d.client.LocationClient, serviceType, identifier, config.PreviewFaultIn)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service definition", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddError("Service definition not found", fmt.Sprintf("no service definition %s", serviceDefinitionID(serviceType, identifier)))
		return
	}
	// There is no configuration to hold status and inherit_level from: they stay null.
	state, diags := serviceDefinitionFlatten(ctx, def, &serviceDefinitionModel{PreviewFaultIn: config.PreviewFaultIn, Status: types.StringNull(), InheritLevel: types.StringNull()})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
