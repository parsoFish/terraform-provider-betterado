package locationlookup

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdklocation "github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ServiceDefinitionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ServiceDefinitionsDataSource)(nil)
)

// serviceDefsAllID is the data source id when no service type narrows the list.
const serviceDefsAllID = "service-definitions"

// ServiceDefinitionsDataSource is the data source for
// betterado_service_definitions: the organisation's service definition
// registry (the location service), optionally narrowed to one service type.
type ServiceDefinitionsDataSource struct {
	client *client.AggregatedClient
}

// NewServiceDefinitionsDataSource returns the betterado_service_definitions data source.
func NewServiceDefinitionsDataSource() datasource.DataSource {
	return &ServiceDefinitionsDataSource{}
}

// serviceDefsMappingModel is one location mapping of a definition.
type serviceDefsMappingModel struct {
	AccessMappingMoniker types.String `tfsdk:"access_mapping_moniker"`
	Location             types.String `tfsdk:"location"`
}

// serviceDefsItemModel is one service definition.
type serviceDefsItemModel struct {
	ID                types.String              `tfsdk:"id"`
	ServiceType       types.String              `tfsdk:"service_type"`
	Identifier        types.String              `tfsdk:"identifier"`
	DisplayName       types.String              `tfsdk:"display_name"`
	Description       types.String              `tfsdk:"description"`
	RelativeToSetting types.String              `tfsdk:"relative_to_setting"`
	RelativePath      types.String              `tfsdk:"relative_path"`
	ToolID            types.String              `tfsdk:"tool_id"`
	ServiceOwner      types.String              `tfsdk:"service_owner"`
	InheritLevel      types.String              `tfsdk:"inherit_level"`
	Status            types.String              `tfsdk:"status"`
	ParentServiceType types.String              `tfsdk:"parent_service_type"`
	ParentIdentifier  types.String              `tfsdk:"parent_identifier"`
	LocationMappings  []serviceDefsMappingModel `tfsdk:"location_mappings"`
	Properties        map[string]string         `tfsdk:"properties"`
	ResourceVersion   types.Int64               `tfsdk:"resource_version"`
	MinVersion        types.String              `tfsdk:"min_version"`
	MaxVersion        types.String              `tfsdk:"max_version"`
	ReleasedVersion   types.String              `tfsdk:"released_version"`
}

// serviceDefsModel is the Terraform state model of the data source.
type serviceDefsModel struct {
	ID          types.String           `tfsdk:"id"`
	ServiceType types.String           `tfsdk:"service_type"`
	Definitions []serviceDefsItemModel `tfsdk:"definitions"`
}

func (d *ServiceDefinitionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_definitions"
}

func serviceDefsComputedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}

func (d *ServiceDefinitionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the service definitions of the Azure DevOps location service (the registry a client uses to find where each service lives; about a thousand on an organisation). `service_type` narrows the list to one service type.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The identifier of the data source: the service type looked up, or `" + serviceDefsAllID + "`.",
			},
			"service_type": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the definitions of this service type (for example `git`).",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"definitions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The service definitions, sorted by service type and identifier.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                  serviceDefsComputedString("The id of the definition, `<service_type>/<identifier>`."),
						"service_type":        serviceDefsComputedString("The type of the service."),
						"identifier":          serviceDefsComputedString("The id (UUID) of the definition."),
						"display_name":        serviceDefsComputedString("The display name."),
						"description":         serviceDefsComputedString("The description."),
						"relative_to_setting": serviceDefsComputedString("What the relative path and the mapping locations are relative to: `context`, `webApplication` or `fullyQualified`."),
						"relative_path":       serviceDefsComputedString("The path of the service, relative to `relative_to_setting`."),
						"tool_id":             serviceDefsComputedString("The tool that owns the definition."),
						"service_owner":       serviceDefsComputedString("The id (UUID) of the service that owns the definition."),
						"inherit_level":       serviceDefsComputedString("The level down to which the definition is inherited: `none`, `deployment`, `account`, `collection` or `all`."),
						"status":              serviceDefsComputedString("The status of the definition: `assigned`, `active` or `moving`."),
						"parent_service_type": serviceDefsComputedString("The service type of the parent definition."),
						"parent_identifier":   serviceDefsComputedString("The id (UUID) of the parent definition."),
						"location_mappings": schema.ListNestedAttribute{
							Computed:    true,
							Description: "Where the service can be reached, one entry per access mapping.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"access_mapping_moniker": serviceDefsComputedString("The moniker of the access mapping."),
									"location":               serviceDefsComputedString("The location (URL) under that access mapping."),
								},
							},
						},
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The properties stored with the definition. A value that is not a string is given as its JSON text.",
						},
						"resource_version": schema.Int64Attribute{Computed: true, Description: "The resource version, when the definition has one."},
						"min_version":      serviceDefsComputedString("The minimum API version the resource supports, when the definition has one."),
						"max_version":      serviceDefsComputedString("The maximum API version the resource supports, when the definition has one."),
						"released_version": serviceDefsComputedString("The latest released (non-preview) API version, when the definition has one."),
					},
				},
			},
		},
	}
}

func (d *ServiceDefinitionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := locationLookupConfigureClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if agg != nil {
		d.client = agg
	}
}

func (d *ServiceDefinitionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.LocationClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_service_definitions data source Read: provider client not configured")
		return
	}

	var model serviceDefsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := sdklocation.GetServiceDefinitionsArgs{}
	id := serviceDefsAllID
	if !model.ServiceType.IsNull() && !model.ServiceType.IsUnknown() {
		serviceType := model.ServiceType.ValueString()
		args.ServiceType = &serviceType
		id = serviceType
	}
	defs, err := d.client.LocationClient.GetServiceDefinitions(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error listing service definitions", err.Error())
		return
	}

	items, err := serviceDefsFlatten(defs)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service definitions", err.Error())
		return
	}
	model.ID = types.StringValue(id)
	model.Definitions = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// serviceDefsFlatten maps the API list to the state model, sorted by service
// type and identifier so the order is stable between reads. An entry without
// an identifier (the service answers a JSON null for an unknown type) is
// skipped; a nil list is an empty one.
func serviceDefsFlatten(defs *[]sdklocation.ServiceDefinition) ([]serviceDefsItemModel, error) {
	out := make([]serviceDefsItemModel, 0)
	if defs == nil {
		return out, nil
	}
	for i := range *defs {
		def := &(*defs)[i]
		if def.Identifier == nil {
			continue
		}
		properties, err := serviceDefsProperties(def.Properties)
		if err != nil {
			return nil, fmt.Errorf("service definition %s: %w", def.Identifier, err)
		}
		item := serviceDefsItemModel{
			ID:                types.StringValue(serviceDefsItemID(def)),
			ServiceType:       locationLookupString(def.ServiceType),
			Identifier:        locationLookupUUID(def.Identifier),
			DisplayName:       locationLookupString(def.DisplayName),
			Description:       locationLookupString(def.Description),
			RelativeToSetting: types.StringNull(),
			RelativePath:      locationLookupString(def.RelativePath),
			ToolID:            locationLookupString(def.ToolId),
			ServiceOwner:      locationLookupUUID(def.ServiceOwner),
			InheritLevel:      types.StringNull(),
			Status:            types.StringNull(),
			ParentServiceType: locationLookupString(def.ParentServiceType),
			ParentIdentifier:  locationLookupUUID(def.ParentIdentifier),
			LocationMappings:  serviceDefsMappings(def.LocationMappings),
			Properties:        properties,
			ResourceVersion:   types.Int64Null(),
			MinVersion:        locationLookupString(def.MinVersion),
			MaxVersion:        locationLookupString(def.MaxVersion),
			ReleasedVersion:   locationLookupString(def.ReleasedVersion),
		}
		if def.RelativeToSetting != nil {
			item.RelativeToSetting = types.StringValue(string(*def.RelativeToSetting))
		}
		if def.InheritLevel != nil {
			item.InheritLevel = types.StringValue(string(*def.InheritLevel))
		}
		if def.Status != nil {
			item.Status = types.StringValue(string(*def.Status))
		}
		if def.ResourceVersion != nil {
			item.ResourceVersion = types.Int64Value(int64(*def.ResourceVersion))
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ServiceType.ValueString() != out[j].ServiceType.ValueString() {
			return out[i].ServiceType.ValueString() < out[j].ServiceType.ValueString()
		}
		return out[i].Identifier.ValueString() < out[j].Identifier.ValueString()
	})
	return out, nil
}

// serviceDefsItemID builds the id of one definition: "<service_type>/<identifier>".
func serviceDefsItemID(def *sdklocation.ServiceDefinition) string {
	serviceType := ""
	if def.ServiceType != nil {
		serviceType = *def.ServiceType
	}
	return serviceType + "/" + def.Identifier.String()
}

// serviceDefsMappings flattens the location mappings; none is an empty list.
func serviceDefsMappings(mappings *[]sdklocation.LocationMapping) []serviceDefsMappingModel {
	out := make([]serviceDefsMappingModel, 0)
	if mappings == nil {
		return out
	}
	for _, m := range *mappings {
		out = append(out, serviceDefsMappingModel{
			AccessMappingMoniker: locationLookupString(m.AccessMappingMoniker),
			Location:             locationLookupString(m.Location),
		})
	}
	return out
}

// serviceDefsProperties flattens the properties bag. The service wraps every
// value as {"$type": ..., "$value": ...}; a string value is returned as is and
// any other value as its JSON text. Anything but an object is an empty bag.
func serviceDefsProperties(raw interface{}) (map[string]string, error) {
	bag, ok := raw.(map[string]interface{})
	if !ok {
		return map[string]string{}, nil
	}
	out := make(map[string]string, len(bag))
	for key, value := range bag {
		if wrapped, isMap := value.(map[string]interface{}); isMap {
			if inner, has := wrapped["$value"]; has {
				value = inner
			}
		}
		if text, isString := value.(string); isString {
			out[key] = text
			continue
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("encoding property %q: %w", key, err)
		}
		out[key] = string(encoded)
	}
	return out, nil
}
