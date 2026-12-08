package location

// datasource_service_definitions_framework.go — terraform-plugin-framework
// implementation of the betterado_location_service_definitions data source: the
// organisation's service definition registry, optionally narrowed to one
// service type or one definition.

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*ServiceDefinitionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ServiceDefinitionsDataSource)(nil)
)

// ServiceDefinitionsDataSource is the data source for betterado_location_service_definitions.
type ServiceDefinitionsDataSource struct {
	client *client.AggregatedClient
}

// NewServiceDefinitionsDataSource returns the service definitions data source.
func NewServiceDefinitionsDataSource() datasource.DataSource {
	return &ServiceDefinitionsDataSource{}
}

type serviceDefinitionsDSModel struct {
	ID          types.String `tfsdk:"id"`
	ServiceType types.String `tfsdk:"service_type"`
	Identifier  types.String `tfsdk:"identifier"`
	Definitions types.List   `tfsdk:"definitions"`
}

func (d *ServiceDefinitionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_location_service_definitions"
}

func serviceDefinitionDSString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}

func (d *ServiceDefinitionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the organisation's service definition registry (the location service). With no argument it lists every definition (about a thousand on a typical organisation); `service_type` narrows it to one service type, and `identifier` with `service_type` to one definition.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The identifier of the data source: the service type and identifier looked up, or `all`.",
			},
			"service_type": schema.StringAttribute{
				Optional:    true,
				Description: "Only the definitions of this service type.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"identifier": schema.StringAttribute{
				Optional:    true,
				Description: "Only the definition with this UUID. Requires `service_type`.",
				Validators: []validator.String{
					serviceDefinitionUUIDValidator{},
					stringvalidator.AlsoRequires(path.MatchRoot("service_type")),
				},
			},
			"definitions": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The definitions found, sorted by service type and identifier.",
				NestedObject: schema.NestedAttributeObject{Attributes: serviceDefinitionDSItemAttributes()},
			},
		},
	}
}

func (d *ServiceDefinitionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := serviceDefinitionConfigureClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *ServiceDefinitionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.LocationClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_location_service_definitions data source Read: provider client not configured")
		return
	}
	var model serviceDefinitionsDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lc := d.client.LocationClient

	var found []location.ServiceDefinition
	id := "all"
	switch {
	case !model.Identifier.IsNull():
		serviceType := model.ServiceType.ValueString()
		identifier, err := uuid.Parse(model.Identifier.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("identifier"), "Invalid identifier", err.Error())
			return
		}
		def, ok, err := serviceDefinitionGet(ctx, lc, serviceType, identifier, types.BoolNull())
		if err != nil {
			resp.Diagnostics.AddError("Error reading service definition", err.Error())
			return
		}
		if !ok {
			resp.Diagnostics.AddError("Service definition not found", fmt.Sprintf("no service definition %s", serviceDefinitionID(serviceType, identifier)))
			return
		}
		found = []location.ServiceDefinition{*def}
		id = serviceDefinitionID(serviceType, identifier)
	default:
		args := location.GetServiceDefinitionsArgs{}
		if !model.ServiceType.IsNull() {
			serviceType := model.ServiceType.ValueString()
			args.ServiceType = &serviceType
			id = serviceType
		}
		list, err := lc.GetServiceDefinitions(ctx, args)
		if err != nil {
			resp.Diagnostics.AddError("Error listing service definitions", err.Error())
			return
		}
		if list != nil {
			found = *list
		}
	}

	items, diags := serviceDefinitionDSItems(ctx, found)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.Definitions = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// serviceDefinitionDSItems flattens the definitions into the data source's
// list, sorted by service type and identifier so the output is stable.
func serviceDefinitionDSItems(ctx context.Context, defs []location.ServiceDefinition) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := make([]attr.Value, 0, len(defs))
	for i := range defs {
		if !serviceDefinitionFound(&defs[i]) {
			continue
		}
		model, d := serviceDefinitionFlatten(ctx, &defs[i], nil)
		diags.Append(d...)
		if d.HasError() {
			continue
		}
		obj, d := types.ObjectValueFrom(ctx, serviceDefinitionObjectTypes, serviceDefinitionItemOf(model))
		diags.Append(d...)
		values = append(values, obj)
	}
	sortServiceDefinitionValues(values)
	list, d := types.ListValue(types.ObjectType{AttrTypes: serviceDefinitionObjectTypes}, values)
	diags.Append(d...)
	return list, diags
}

// serviceDefinitionDSItemAttributes is the attribute set of one listed definition,
// shared with betterado_connection_data's location_service_data.service_definitions.
func serviceDefinitionDSItemAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                  serviceDefinitionDSString("The definition id, `<service_type>/<identifier>`."),
		"service_type":        serviceDefinitionDSString("The type of the service."),
		"identifier":          serviceDefinitionDSString("The UUID of the definition."),
		"display_name":        serviceDefinitionDSString("The display name."),
		"description":         serviceDefinitionDSString("The description."),
		"relative_to_setting": serviceDefinitionDSString("How the relative path and mapping locations are resolved."),
		"relative_path":       serviceDefinitionDSString("The path of the service."),
		"tool_id":             serviceDefinitionDSString("The tool that owns the definition."),
		"service_owner":       serviceDefinitionDSString("The UUID of the service that owns the definition."),
		"inherit_level":       serviceDefinitionDSString("The level down to which the definition is inherited."),
		"status":              serviceDefinitionDSString("The status of the definition."),
		"parent_service_type": serviceDefinitionDSString("The service type of the parent definition."),
		"parent_identifier":   serviceDefinitionDSString("The UUID of the parent definition."),
		"location_mappings": schema.SetNestedAttribute{
			Computed:    true,
			Description: "The locations of the service, one per access mapping.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"access_mapping_moniker": serviceDefinitionDSString("The moniker of the access mapping."),
					"location":               serviceDefinitionDSString("The location (URL) under that access mapping."),
				},
			},
		},
		"properties":       schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "String properties stored with the definition."},
		"resource_version": schema.Int64Attribute{Computed: true, Description: "The resource version, when the definition has one."},
		"min_version":      serviceDefinitionDSString("The minimum API version, when the definition has one."),
		"max_version":      serviceDefinitionDSString("The maximum API version, when the definition has one."),
		"released_version": serviceDefinitionDSString("The latest released API version, when the definition has one."),
	}
}
