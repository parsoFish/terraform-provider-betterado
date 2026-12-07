package servicedefinition

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	// serviceDefinitionPropertyType and serviceDefinitionPropertyValue are the
	// keys of the typed envelope the service wraps every property value in.
	serviceDefinitionPropertyType  = "$type"
	serviceDefinitionPropertyValue = "$value"
	serviceDefinitionStringType    = "System.String"
)

// The service is eventually consistent after a write: the upsert returns no
// body, so a read straight after it can still show the old definition (or none).
var (
	serviceDefinitionPollTimeout  = 90 * time.Second
	serviceDefinitionPollInterval = 2 * time.Second
)

var (
	serviceDefinitionInheritLevels = []string{
		string(location.InheritLevelValues.None),
		string(location.InheritLevelValues.Deployment),
		string(location.InheritLevelValues.Account),
		string(location.InheritLevelValues.Collection),
		string(location.InheritLevelValues.All),
	}
	serviceDefinitionRelativeToSettings = []string{
		string(location.RelativeToSettingValues.Context),
		string(location.RelativeToSettingValues.WebApplication),
		string(location.RelativeToSettingValues.FullyQualified),
	}
	serviceDefinitionStatuses = []string{
		string(location.ServiceStatusValues.Assigned),
		string(location.ServiceStatusValues.Active),
		string(location.ServiceStatusValues.Moving),
	}
)

// serviceDefinitionMappingModel is one entry of location_mappings.
type serviceDefinitionMappingModel struct {
	AccessMappingMoniker types.String `tfsdk:"access_mapping_moniker"`
	Location             types.String `tfsdk:"location"`
}

var serviceDefinitionMappingType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"access_mapping_moniker": types.StringType,
	"location":               types.StringType,
}}

// serviceDefinitionModel is the state of the resource and of the data source.
type serviceDefinitionModel struct {
	ID                types.String `tfsdk:"id"`
	ServiceType       types.String `tfsdk:"service_type"`
	Identifier        types.String `tfsdk:"identifier"`
	DisplayName       types.String `tfsdk:"display_name"`
	Description       types.String `tfsdk:"description"`
	RelativePath      types.String `tfsdk:"relative_path"`
	RelativeToSetting types.String `tfsdk:"relative_to_setting"`
	ToolID            types.String `tfsdk:"tool_id"`
	ParentServiceType types.String `tfsdk:"parent_service_type"`
	ParentIdentifier  types.String `tfsdk:"parent_identifier"`
	ServiceOwner      types.String `tfsdk:"service_owner"`
	Status            types.String `tfsdk:"status"`
	InheritLevel      types.String `tfsdk:"inherit_level"`
	LocationMappings  types.List   `tfsdk:"location_mappings"`
	Properties        types.Map    `tfsdk:"properties"`
	PreviewFaultIn    types.Bool   `tfsdk:"preview_fault_in"`
	MinVersion        types.String `tfsdk:"min_version"`
	MaxVersion        types.String `tfsdk:"max_version"`
	ReleasedVersion   types.String `tfsdk:"released_version"`
	ResourceVersion   types.Int64  `tfsdk:"resource_version"`
}

func serviceDefinitionKnown(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

func serviceDefinitionStringPtr(v types.String) *string {
	if !serviceDefinitionKnown(v) {
		return nil
	}
	s := v.ValueString()
	return &s
}

func serviceDefinitionUUIDPtr(v types.String, field string) (*uuid.UUID, error) {
	if !serviceDefinitionKnown(v) {
		return nil, nil
	}
	id, err := uuid.Parse(v.ValueString())
	if err != nil {
		return nil, fmt.Errorf("%s %q is not a valid UUID: %w", field, v.ValueString(), err)
	}
	return &id, nil
}

// serviceDefinitionIDOf is the Terraform id: "<service_type>/<identifier>".
func serviceDefinitionIDOf(serviceType, identifier string) string {
	return serviceType + "/" + identifier
}

// serviceDefinitionParseID splits an import id of the form
// "<service_type>/<identifier>".
func serviceDefinitionParseID(id string) (string, uuid.UUID, error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
		return "", uuid.Nil, fmt.Errorf("import id %q must have the form <service_type>/<identifier>", id)
	}
	identifier, err := uuid.Parse(parts[1])
	if err != nil {
		return "", uuid.Nil, fmt.Errorf("import id %q: identifier %q is not a UUID: %w", id, parts[1], err)
	}
	return parts[0], identifier, nil
}

// serviceDefinitionExpand builds the API object a model asks for. An attribute
// that is null or unknown is left out of the request.
func serviceDefinitionExpand(ctx context.Context, m serviceDefinitionModel) (*location.ServiceDefinition, diag.Diagnostics) {
	var diags diag.Diagnostics
	def := &location.ServiceDefinition{
		ServiceType:       serviceDefinitionStringPtr(m.ServiceType),
		DisplayName:       serviceDefinitionStringPtr(m.DisplayName),
		Description:       serviceDefinitionStringPtr(m.Description),
		RelativePath:      serviceDefinitionStringPtr(m.RelativePath),
		ToolId:            serviceDefinitionStringPtr(m.ToolID),
		ParentServiceType: serviceDefinitionStringPtr(m.ParentServiceType),
	}
	var err error
	if def.Identifier, err = serviceDefinitionUUIDPtr(m.Identifier, "identifier"); err != nil {
		diags.AddError("Invalid identifier", err.Error())
	}
	if def.ParentIdentifier, err = serviceDefinitionUUIDPtr(m.ParentIdentifier, "parent_identifier"); err != nil {
		diags.AddError("Invalid parent_identifier", err.Error())
	}
	if def.ServiceOwner, err = serviceDefinitionUUIDPtr(m.ServiceOwner, "service_owner"); err != nil {
		diags.AddError("Invalid service_owner", err.Error())
	}
	if v := serviceDefinitionStringPtr(m.RelativeToSetting); v != nil {
		s := location.RelativeToSetting(*v)
		def.RelativeToSetting = &s
	}
	if v := serviceDefinitionStringPtr(m.Status); v != nil {
		s := location.ServiceStatus(*v)
		def.Status = &s
	}
	if v := serviceDefinitionStringPtr(m.InheritLevel); v != nil {
		s := location.InheritLevel(*v)
		def.InheritLevel = &s
	}

	if serviceDefinitionKnown(m.LocationMappings) {
		var mappings []serviceDefinitionMappingModel
		diags.Append(m.LocationMappings.ElementsAs(ctx, &mappings, false)...)
		out := make([]location.LocationMapping, 0, len(mappings))
		for _, mapping := range mappings {
			out = append(out, location.LocationMapping{
				AccessMappingMoniker: serviceDefinitionStringPtr(mapping.AccessMappingMoniker),
				Location:             serviceDefinitionStringPtr(mapping.Location),
			})
		}
		def.LocationMappings = &out
	}

	if serviceDefinitionKnown(m.Properties) {
		props := make(map[string]interface{}, len(m.Properties.Elements()))
		for k, v := range m.Properties.Elements() {
			s, ok := v.(types.String)
			if !ok || !serviceDefinitionKnown(s) {
				diags.AddError("Invalid property", fmt.Sprintf("property %q must be a known string", k))
				continue
			}
			props[k] = map[string]interface{}{
				serviceDefinitionPropertyType:  serviceDefinitionStringType,
				serviceDefinitionPropertyValue: s.ValueString(),
			}
		}
		def.Properties = props
	}
	return def, diags
}

// serviceDefinitionPropertyText renders one property value as text: the value
// of a typed envelope, a plain string as it is, anything else as JSON.
func serviceDefinitionPropertyText(v interface{}) (string, error) {
	if envelope, ok := v.(map[string]interface{}); ok {
		if inner, found := envelope[serviceDefinitionPropertyValue]; found {
			return serviceDefinitionPropertyText(inner)
		}
	}
	if s, ok := v.(string); ok {
		return s, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func serviceDefinitionFlattenProperties(raw interface{}, diags *diag.Diagnostics) types.Map {
	props, ok := raw.(map[string]interface{})
	if !ok || len(props) == 0 {
		return types.MapNull(types.StringType)
	}
	elems := make(map[string]attr.Value, len(props))
	for k, v := range props {
		text, err := serviceDefinitionPropertyText(v)
		if err != nil {
			diags.AddError("Reading a property", fmt.Sprintf("property %q: %s", k, err))
			continue
		}
		elems[k] = types.StringValue(text)
	}
	return types.MapValueMust(types.StringType, elems)
}

// serviceDefinitionString is the server's value, or null when the server holds
// none (it reports an unset text as absent or empty).
func serviceDefinitionString(got *string) types.String {
	if got == nil || *got == "" {
		return types.StringNull()
	}
	return types.StringValue(*got)
}

func serviceDefinitionUUID(got *uuid.UUID) types.String {
	if got == nil {
		return types.StringNull()
	}
	return types.StringValue(got.String())
}

// serviceDefinitionKept is the server's value, or the prior one when the
// server does not echo the field back (status and inheritLevel are accepted on
// write but never returned).
func serviceDefinitionKept(got *string, prior types.String) types.String {
	if got != nil && *got != "" {
		return types.StringValue(*got)
	}
	if serviceDefinitionKnown(prior) {
		return prior
	}
	return types.StringNull()
}

func serviceDefinitionMappingKey(m serviceDefinitionMappingModel) string {
	return m.AccessMappingMoniker.ValueString() + "\x00" + m.Location.ValueString()
}

// serviceDefinitionFlattenMappings keeps the prior order when the server holds
// the same mappings, so a reordering by the service is not a diff.
func serviceDefinitionFlattenMappings(ctx context.Context, got *[]location.LocationMapping, prior types.List, diags *diag.Diagnostics) types.List {
	if got == nil || len(*got) == 0 {
		return types.ListNull(serviceDefinitionMappingType)
	}
	mappings := make([]serviceDefinitionMappingModel, 0, len(*got))
	for _, m := range *got {
		mappings = append(mappings, serviceDefinitionMappingModel{
			AccessMappingMoniker: types.StringPointerValue(m.AccessMappingMoniker),
			Location:             types.StringPointerValue(m.Location),
		})
	}
	if serviceDefinitionKnown(prior) {
		var priorMappings []serviceDefinitionMappingModel
		if !prior.ElementsAs(ctx, &priorMappings, false).HasError() && serviceDefinitionSameMappings(priorMappings, mappings) {
			mappings = priorMappings
		}
	}
	list, d := types.ListValueFrom(ctx, serviceDefinitionMappingType, mappings)
	diags.Append(d...)
	return list
}

func serviceDefinitionSameMappings(a, b []serviceDefinitionMappingModel) bool {
	if len(a) != len(b) {
		return false
	}
	ka, kb := make([]string, 0, len(a)), make([]string, 0, len(b))
	for i := range a {
		ka = append(ka, serviceDefinitionMappingKey(a[i]))
		kb = append(kb, serviceDefinitionMappingKey(b[i]))
	}
	sort.Strings(ka)
	sort.Strings(kb)
	for i := range ka {
		if ka[i] != kb[i] {
			return false
		}
	}
	return true
}

// serviceDefinitionFlatten maps an API definition to a model. prior supplies
// what the server never echoes (status, inherit_level, preview_fault_in) and the
// order of location_mappings.
func serviceDefinitionFlatten(ctx context.Context, def *location.ServiceDefinition, prior serviceDefinitionModel) (serviceDefinitionModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	serviceType := prior.ServiceType
	if def.ServiceType != nil {
		serviceType = types.StringValue(*def.ServiceType)
	}
	identifier := prior.Identifier
	if def.Identifier != nil {
		identifier = types.StringValue(def.Identifier.String())
	}
	m := serviceDefinitionModel{
		ServiceType:       serviceType,
		Identifier:        identifier,
		DisplayName:       serviceDefinitionString(def.DisplayName),
		Description:       serviceDefinitionString(def.Description),
		RelativePath:      serviceDefinitionString(def.RelativePath),
		ToolID:            serviceDefinitionString(def.ToolId),
		ParentServiceType: serviceDefinitionString(def.ParentServiceType),
		ParentIdentifier:  serviceDefinitionUUID(def.ParentIdentifier),
		ServiceOwner:      serviceDefinitionUUID(def.ServiceOwner),
		PreviewFaultIn:    prior.PreviewFaultIn,
		MinVersion:        serviceDefinitionString(def.MinVersion),
		MaxVersion:        serviceDefinitionString(def.MaxVersion),
		ReleasedVersion:   serviceDefinitionString(def.ReleasedVersion),
		ResourceVersion:   types.Int64Null(),
		LocationMappings:  serviceDefinitionFlattenMappings(ctx, def.LocationMappings, prior.LocationMappings, &diags),
		Properties:        serviceDefinitionFlattenProperties(def.Properties, &diags),
	}
	if serviceType.IsUnknown() || identifier.IsUnknown() {
		m.ID = types.StringUnknown()
	} else {
		m.ID = types.StringValue(serviceDefinitionIDOf(serviceType.ValueString(), identifier.ValueString()))
	}
	if def.ResourceVersion != nil {
		m.ResourceVersion = types.Int64Value(int64(*def.ResourceVersion))
	}
	m.RelativeToSetting = types.StringNull()
	if def.RelativeToSetting != nil && *def.RelativeToSetting != "" {
		m.RelativeToSetting = types.StringValue(string(*def.RelativeToSetting))
	}
	var status, inherit *string
	if def.Status != nil {
		s := string(*def.Status)
		status = &s
	}
	if def.InheritLevel != nil {
		s := string(*def.InheritLevel)
		inherit = &s
	}
	m.Status = serviceDefinitionKept(status, prior.Status)
	m.InheritLevel = serviceDefinitionKept(inherit, prior.InheritLevel)
	return m, diags
}

// serviceDefinitionGet reads one definition. The service answers a definition
// that does not exist with 200 and a null body, so an empty object is "not
// found" as well as a 404. It returns (nil, nil) for a missing definition.
func serviceDefinitionGet(ctx context.Context, c *client.AggregatedClient, serviceType string, identifier uuid.UUID, preview types.Bool) (*location.ServiceDefinition, error) {
	args := location.GetServiceDefinitionArgs{ServiceType: &serviceType, Identifier: &identifier}
	if serviceDefinitionKnown(preview) {
		v := preview.ValueBool()
		args.PreviewFaultIn = &v
	}
	def, err := c.LocationClient.GetServiceDefinition(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if def == nil || def.Identifier == nil {
		return nil, nil
	}
	return def, nil
}

// serviceDefinitionWait polls done until it reports true, the context ends or
// the poll timeout passes.
func serviceDefinitionWait(ctx context.Context, what string, done func() (bool, error)) error {
	deadline := time.Now().Add(serviceDefinitionPollTimeout)
	for {
		ok, err := done()
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("timed out after %s waiting for %s", serviceDefinitionPollTimeout, what)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(serviceDefinitionPollInterval):
		}
	}
}

func serviceDefinitionSamePtr(want, got *string) bool {
	if want == nil {
		return got == nil || *got == ""
	}
	return got != nil && *got == *want
}

// serviceDefinitionReflects reports whether got shows what was written as want.
// The fields the service never echoes (status, inheritLevel) are not compared.
func serviceDefinitionReflects(want, got *location.ServiceDefinition) bool {
	if got == nil || got.Identifier == nil {
		return false
	}
	if !serviceDefinitionSamePtr(want.DisplayName, got.DisplayName) ||
		!serviceDefinitionSamePtr(want.Description, got.Description) ||
		!serviceDefinitionSamePtr(want.RelativePath, got.RelativePath) ||
		!serviceDefinitionSamePtr(want.ToolId, got.ToolId) ||
		!serviceDefinitionSamePtr(want.ParentServiceType, got.ParentServiceType) {
		return false
	}
	if want.ParentIdentifier != nil && (got.ParentIdentifier == nil || *got.ParentIdentifier != *want.ParentIdentifier) {
		return false
	}
	if want.ParentIdentifier == nil && got.ParentIdentifier != nil {
		return false
	}
	if want.RelativeToSetting != nil && (got.RelativeToSetting == nil || *got.RelativeToSetting != *want.RelativeToSetting) {
		return false
	}
	if want.RelativeToSetting == nil && got.RelativeToSetting != nil {
		return false
	}
	return serviceDefinitionSameWireMappings(want.LocationMappings, got.LocationMappings) &&
		serviceDefinitionSameWireProperties(want.Properties, got.Properties)
}

func serviceDefinitionSameWireMappings(want, got *[]location.LocationMapping) bool {
	key := func(m location.LocationMapping) string {
		s := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		return s(m.AccessMappingMoniker) + "\x00" + s(m.Location)
	}
	keys := func(p *[]location.LocationMapping) []string {
		var out []string
		if p != nil {
			for _, m := range *p {
				out = append(out, key(m))
			}
		}
		sort.Strings(out)
		return out
	}
	a, b := keys(want), keys(got)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func serviceDefinitionWireProperties(raw interface{}) map[string]string {
	out := map[string]string{}
	props, ok := raw.(map[string]interface{})
	if !ok {
		return out
	}
	for k, v := range props {
		text, err := serviceDefinitionPropertyText(v)
		if err != nil {
			text = fmt.Sprintf("%v", v)
		}
		out[k] = text
	}
	return out
}

func serviceDefinitionSameWireProperties(want, got interface{}) bool {
	a, b := serviceDefinitionWireProperties(want), serviceDefinitionWireProperties(got)
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if other, ok := b[k]; !ok || other != v {
			return false
		}
	}
	return true
}

// serviceDefinitionUpsert writes the definition (the API upserts by service
// type and identifier) and waits until a read shows it. The write returns no
// body, so the state is built from that confirming read.
func serviceDefinitionUpsert(ctx context.Context, c *client.AggregatedClient, def *location.ServiceDefinition, preview types.Bool) (*location.ServiceDefinition, error) {
	if def.ServiceType == nil || def.Identifier == nil {
		return nil, fmt.Errorf("a service definition needs a service type and an identifier")
	}
	count := 1
	values := []interface{}{def}
	err := c.LocationClient.UpdateServiceDefinitions(ctx, location.UpdateServiceDefinitionsArgs{
		ServiceDefinitions: &azuredevops.VssJsonCollectionWrapper{Count: &count, Value: &values},
	})
	if err != nil {
		return nil, fmt.Errorf("writing service definition %s: %w", serviceDefinitionIDOf(*def.ServiceType, def.Identifier.String()), err)
	}
	var confirmed *location.ServiceDefinition
	err = serviceDefinitionWait(ctx, "the service definition to show what was written", func() (bool, error) {
		got, getErr := serviceDefinitionGet(ctx, c, *def.ServiceType, *def.Identifier, preview)
		if getErr != nil {
			return false, getErr
		}
		if serviceDefinitionReflects(def, got) {
			confirmed = got
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		return nil, fmt.Errorf("service definition %s: %w", serviceDefinitionIDOf(*def.ServiceType, def.Identifier.String()), err)
	}
	return confirmed, nil
}

// serviceDefinitionRemove deletes the definition and waits until it is gone.
func serviceDefinitionRemove(ctx context.Context, c *client.AggregatedClient, serviceType string, identifier uuid.UUID) error {
	err := c.LocationClient.DeleteServiceDefinition(ctx, location.DeleteServiceDefinitionArgs{ServiceType: &serviceType, Identifier: &identifier})
	if err != nil && !utils.ResponseWasNotFound(err) {
		return fmt.Errorf("deleting service definition %s: %w", serviceDefinitionIDOf(serviceType, identifier.String()), err)
	}
	return serviceDefinitionWait(ctx, "the service definition to be gone", func() (bool, error) {
		got, getErr := serviceDefinitionGet(ctx, c, serviceType, identifier, types.BoolNull())
		return got == nil, getErr
	})
}
