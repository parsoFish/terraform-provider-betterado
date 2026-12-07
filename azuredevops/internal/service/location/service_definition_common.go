package location

// service_definition_common.go — the shared model, request builder, flatten
// and settle logic of the betterado_location_service_definition resource and
// the betterado_location_service_definitions data source.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// serviceDefinitionSettleTimeout bounds the wait for the service to serve a
// written definition (a variable so unit tests can shorten it).
var serviceDefinitionSettleTimeout = 2 * time.Minute

// errServiceDefinitionStale is returned by a read that does not yet reflect the
// write; it is the only error the settle loop retries.
var errServiceDefinitionStale = errors.New("the service does not serve the written service definition yet")

// serviceDefinitionIDSeparator joins the service type and the identifier in the
// resource id.
const serviceDefinitionIDSeparator = "/"

// serviceDefinitionMappingTypes is the attribute type of one location mapping.
var serviceDefinitionMappingTypes = map[string]attr.Type{
	"access_mapping_moniker": types.StringType,
	"location":               types.StringType,
}

// serviceDefinitionObjectTypes is the attribute type of one definition as the
// data source lists it: the resource model without anything extra.
var serviceDefinitionObjectTypes = map[string]attr.Type{
	"id":                  types.StringType,
	"service_type":        types.StringType,
	"identifier":          types.StringType,
	"display_name":        types.StringType,
	"description":         types.StringType,
	"relative_to_setting": types.StringType,
	"relative_path":       types.StringType,
	"tool_id":             types.StringType,
	"service_owner":       types.StringType,
	"inherit_level":       types.StringType,
	"status":              types.StringType,
	"parent_service_type": types.StringType,
	"parent_identifier":   types.StringType,
	"location_mappings":   types.SetType{ElemType: types.ObjectType{AttrTypes: serviceDefinitionMappingTypes}},
	"properties":          types.MapType{ElemType: types.StringType},
	"resource_version":    types.Int64Type,
	"min_version":         types.StringType,
	"max_version":         types.StringType,
	"released_version":    types.StringType,
}

// serviceDefinitionMappingModel is one entry of location_mappings.
type serviceDefinitionMappingModel struct {
	AccessMappingMoniker types.String `tfsdk:"access_mapping_moniker"`
	Location             types.String `tfsdk:"location"`
}

// serviceDefinitionID builds the resource id.
func serviceDefinitionID(serviceType string, identifier uuid.UUID) string {
	return serviceType + serviceDefinitionIDSeparator + identifier.String()
}

// parseServiceDefinitionID splits "<service_type>/<identifier>".
func parseServiceDefinitionID(id string) (string, uuid.UUID, error) {
	for i := len(id) - 1; i > 0; i-- {
		if id[i:i+1] != serviceDefinitionIDSeparator {
			continue
		}
		identifier, err := uuid.Parse(id[i+1:])
		if err != nil || id[:i] == "" {
			break
		}
		return id[:i], identifier, nil
	}
	return "", uuid.Nil, fmt.Errorf("invalid service definition id %q: expected \"<service_type>/<identifier>\" with the identifier a UUID", id)
}

// serviceDefinitionConfigureClient extracts the aggregated client from the
// provider data of a resource or data source.
func serviceDefinitionConfigureClient(providerData any) (*client.AggregatedClient, diag.Diagnostics) {
	var d diag.Diagnostics
	if providerData == nil {
		return nil, d
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		d.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", providerData))
		return nil, d
	}
	return agg, d
}

// serviceDefinitionString converts an optional API string to a framework value,
// null when the service omitted it.
func serviceDefinitionString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// serviceDefinitionUUID converts an optional API UUID to a framework value,
// null when the service omitted it.
func serviceDefinitionUUID(u *uuid.UUID) types.String {
	if u == nil {
		return types.StringNull()
	}
	return types.StringValue(u.String())
}

// serviceDefinitionFound reports whether a lookup returned a definition: the
// service answers 200 with a JSON null for an identifier it does not know.
func serviceDefinitionFound(def *location.ServiceDefinition) bool {
	return def != nil && def.Identifier != nil
}

// serviceDefinitionProperties flattens the properties bag. The service wraps
// every value as {"$type": ..., "$value": ...}; a string value is returned as
// is and any other value as its JSON text.
func serviceDefinitionProperties(raw interface{}) map[string]string {
	bag, ok := raw.(map[string]interface{})
	if !ok || len(bag) == 0 {
		return map[string]string{}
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
			out[key] = fmt.Sprintf("%v", value)
			continue
		}
		out[key] = string(encoded)
	}
	return out
}

// serviceDefinitionMappings returns the location mappings sorted by moniker.
func serviceDefinitionMappings(def *location.ServiceDefinition) []serviceDefinitionMappingModel {
	out := []serviceDefinitionMappingModel{}
	if def.LocationMappings == nil {
		return out
	}
	for _, m := range *def.LocationMappings {
		out = append(out, serviceDefinitionMappingModel{
			AccessMappingMoniker: serviceDefinitionString(m.AccessMappingMoniker),
			Location:             serviceDefinitionString(m.Location),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].AccessMappingMoniker.ValueString() < out[j].AccessMappingMoniker.ValueString()
	})
	return out
}

// serviceDefinitionWriteBody builds one definition of a PATCH request. The
// service removes a location mapping whose location is null, so every mapping
// in removed is sent with an explicit null.
func serviceDefinitionWriteBody(model *serviceDefinitionModel, identifier uuid.UUID, mappings []serviceDefinitionMappingModel, removed []string, properties map[string]string) map[string]interface{} {
	body := map[string]interface{}{
		"serviceType": model.ServiceType.ValueString(),
		"identifier":  identifier.String(),
	}
	setString := func(key string, v types.String) {
		if !v.IsNull() && !v.IsUnknown() {
			body[key] = v.ValueString()
		}
	}
	setString("displayName", model.DisplayName)
	setString("description", model.Description)
	setString("relativeToSetting", model.RelativeToSetting)
	setString("relativePath", model.RelativePath)
	setString("toolId", model.ToolID)
	setString("serviceOwner", model.ServiceOwner)
	setString("inheritLevel", model.InheritLevel)
	setString("status", model.Status)
	setString("parentServiceType", model.ParentServiceType)
	setString("parentIdentifier", model.ParentIdentifier)

	wire := make([]map[string]interface{}, 0, len(mappings)+len(removed))
	for _, m := range mappings {
		wire = append(wire, map[string]interface{}{
			"accessMappingMoniker": m.AccessMappingMoniker.ValueString(),
			"location":             m.Location.ValueString(),
		})
	}
	for _, moniker := range removed {
		wire = append(wire, map[string]interface{}{"accessMappingMoniker": moniker, "location": nil})
	}
	body["locationMappings"] = wire

	if len(properties) > 0 {
		bag := make(map[string]interface{}, len(properties))
		for key, value := range properties {
			bag[key] = map[string]interface{}{"$type": "System.String", "$value": value}
		}
		body["properties"] = bag
	}
	return body
}

// serviceDefinitionPatch sends one definition through the update route.
func serviceDefinitionPatch(ctx context.Context, lc location.Client, body map[string]interface{}) error {
	items := []interface{}{body}
	count := len(items)
	return lc.UpdateServiceDefinitions(ctx, location.UpdateServiceDefinitionsArgs{
		ServiceDefinitions: &azuredevops.VssJsonCollectionWrapper{Count: &count, Value: &items},
	})
}

// serviceDefinitionGet reads one definition; found is false when the service
// does not know the identifier.
func serviceDefinitionGet(ctx context.Context, lc location.Client, serviceType string, identifier uuid.UUID) (*location.ServiceDefinition, bool, error) {
	def, err := lc.GetServiceDefinition(ctx, location.GetServiceDefinitionArgs{ServiceType: &serviceType, Identifier: &identifier})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if !serviceDefinitionFound(def) {
		return nil, false, nil
	}
	return def, true, nil
}

// serviceDefinitionSettle reads the definition until accept reports that it
// reflects the write. The service is eventually consistent after a write, so a
// read right after PATCH can answer with nothing or with the old value.
func serviceDefinitionSettle(ctx context.Context, lc location.Client, serviceType string, identifier uuid.UUID, accept func(*location.ServiceDefinition) bool) (*location.ServiceDefinition, error) {
	var settled *location.ServiceDefinition
	err := utils.RetryOnCondition(ctx, serviceDefinitionSettleTimeout, func() error {
		def, found, err := serviceDefinitionGet(ctx, lc, serviceType, identifier)
		if err != nil {
			return err
		}
		if !found || !accept(def) {
			return errServiceDefinitionStale
		}
		settled = def
		return nil
	}, func(err error) bool { return errors.Is(err, errServiceDefinitionStale) })
	if err != nil {
		return nil, err
	}
	return settled, nil
}

// serviceDefinitionUUIDValidator rejects a string that is not a UUID.
type serviceDefinitionUUIDValidator struct{}

func (serviceDefinitionUUIDValidator) Description(_ context.Context) string {
	return "value must be a UUID"
}

func (v serviceDefinitionUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (serviceDefinitionUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	parsed, err := uuid.Parse(value)
	if err != nil || parsed.String() != value {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID", fmt.Sprintf("%q is not a UUID in lower-case 8-4-4-4-12 form", value))
	}
}

// sortServiceDefinitionValues orders flattened definitions by id.
func sortServiceDefinitionValues(values []attr.Value) {
	key := func(v attr.Value) string {
		if obj, ok := v.(types.Object); ok {
			if id, ok := obj.Attributes()["id"].(types.String); ok {
				return id.ValueString()
			}
		}
		return ""
	}
	sort.SliceStable(values, func(i, j int) bool { return key(values[i]) < key(values[j]) })
}
