package profile

import (
	"bytes"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// profileCoreContactWithOffers, profileCoreCountryName and profileCoreAvatar are
// the keys of the core attributes surfaced as top-level attributes.
const (
	profileCoreContactWithOffers = "ContactWithOffers"
	profileCoreCountryName       = "CountryName"
	profileCoreAvatar            = "Avatar"
)

var (
	profileDescriptorAttrTypes = map[string]attr.Type{
		"attribute_name": types.StringType,
		"container_name": types.StringType,
	}

	profileCoreAttrTypes = map[string]attr.Type{
		"descriptor": types.ObjectType{AttrTypes: profileDescriptorAttrTypes},
		"revision":   types.Int64Type,
		"time_stamp": types.StringType,
		"value":      types.StringType,
	}

	profileContainerAttrTypes = map[string]attr.Type{
		"descriptor_attribute_name": types.StringType,
		"descriptor_container_name": types.StringType,
		"revision":                  types.Int64Type,
		"time_stamp":                types.StringType,
		"value":                     types.StringType,
	}

	profileContainerTypes = map[string]attr.Type{
		"container_name": types.StringType,
		"revision":       types.Int64Type,
		"attributes":     types.MapType{ElemType: types.ObjectType{AttrTypes: profileContainerAttrTypes}},
	}
)

// profileRawIsNull reports whether a raw JSON value is absent or JSON null.
func profileRawIsNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// profileRawToString renders a raw attribute value for state: a JSON string is
// unquoted, null is a null string, and any other value (number, bool, object)
// is its compact JSON text.
func profileRawToString(raw json.RawMessage) types.String {
	if profileRawIsNull(raw) {
		return types.StringNull()
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return types.StringValue(s)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return types.StringValue(string(bytes.TrimSpace(raw)))
	}
	return types.StringValue(compact.String())
}

// profileRawToBool decodes a raw attribute value as a bool; anything else
// (absent, null, wrong type) is a null bool.
func profileRawToBool(raw json.RawMessage) types.Bool {
	var b bool
	if profileRawIsNull(raw) || json.Unmarshal(raw, &b) != nil {
		return types.BoolNull()
	}
	return types.BoolValue(b)
}

// profileRawToInterface decodes a raw attribute value for extractStringAttr.
func profileRawToInterface(raw json.RawMessage) interface{} {
	if profileRawIsNull(raw) {
		return nil
	}
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return v
}

func profileStringPtr(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func profileInt64Ptr(n *int64) types.Int64 {
	if n == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*n)
}

// profileDescriptorObject flattens an attribute descriptor.
func profileDescriptorObject(d *vspsDescriptor) (types.Object, diag.Diagnostics) {
	if d == nil {
		return types.ObjectNull(profileDescriptorAttrTypes), nil
	}
	return types.ObjectValue(profileDescriptorAttrTypes, map[string]attr.Value{
		"attribute_name": profileStringPtr(d.AttributeName),
		"container_name": profileStringPtr(d.ContainerName),
	})
}

// profileFlattenCoreAttributes flattens the coreAttributes bag; a nil bag (the
// service omits it when details is false) is a null map.
func profileFlattenCoreAttributes(core map[string]vspsProfileAttr) (types.Map, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: profileCoreAttrTypes}
	if core == nil {
		return types.MapNull(elemType), nil
	}
	var diags diag.Diagnostics
	elems := make(map[string]attr.Value, len(core))
	for name, a := range core {
		descriptor, d := profileDescriptorObject(a.Descriptor)
		diags.Append(d...)
		obj, d := types.ObjectValue(profileCoreAttrTypes, map[string]attr.Value{
			"descriptor": descriptor,
			"revision":   profileInt64Ptr(a.Revision),
			"time_stamp": profileStringPtr(a.TimeStamp),
			"value":      profileRawToString(a.Value),
		})
		diags.Append(d...)
		elems[name] = obj
	}
	if diags.HasError() {
		return types.MapNull(elemType), diags
	}
	m, d := types.MapValue(elemType, elems)
	diags.Append(d...)
	return m, diags
}

// profileFlattenContainer flattens the application attribute container; nil
// (the service returns none unless the profile has application attributes) is
// a null object.
func profileFlattenContainer(c *vspsAttrContainer) (types.Object, diag.Diagnostics) {
	if c == nil {
		return types.ObjectNull(profileContainerTypes), nil
	}
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: profileContainerAttrTypes}
	attributes := types.MapNull(elemType)
	if c.Attributes != nil {
		elems := make(map[string]attr.Value, len(c.Attributes))
		for name, a := range c.Attributes {
			var attrName, containerName *string
			if a.Descriptor != nil {
				attrName, containerName = a.Descriptor.AttributeName, a.Descriptor.ContainerName
			}
			obj, d := types.ObjectValue(profileContainerAttrTypes, map[string]attr.Value{
				"descriptor_attribute_name": profileStringPtr(attrName),
				"descriptor_container_name": profileStringPtr(containerName),
				"revision":                  profileInt64Ptr(a.Revision),
				"time_stamp":                profileStringPtr(a.TimeStamp),
				"value":                     profileRawToString(a.Value),
			})
			diags.Append(d...)
			elems[name] = obj
		}
		m, d := types.MapValue(elemType, elems)
		diags.Append(d...)
		attributes = m
	}
	if diags.HasError() {
		return types.ObjectNull(profileContainerTypes), diags
	}
	obj, d := types.ObjectValue(profileContainerTypes, map[string]attr.Value{
		"container_name": profileStringPtr(c.ContainerName),
		"revision":       profileInt64Ptr(c.Revision),
		"attributes":     attributes,
	})
	diags.Append(d...)
	return obj, diags
}

// profileApplyProfile copies a wire profile into model. The id and the request
// options (details, core_attributes_filter) are left as configured.
func profileApplyProfile(model *profileDataModel, p *vspsProfile) diag.Diagnostics {
	var diags diag.Diagnostics

	model.DisplayName = types.StringValue(p.DisplayName)
	model.EmailAddress = types.StringValue(p.EmailAddress)
	model.PublicAlias = types.StringValue(p.PublicAlias)
	model.CoreRevision = profileInt64Ptr(p.CoreRevision)

	// Avatar is a coreAttribute: empty when absent.
	avatarURL := ""
	if av, ok := p.CoreAttributes[profileCoreAvatar]; ok {
		avatarURL = extractStringAttr(profileRawToInterface(av.Value))
	}
	model.AvatarURL = types.StringValue(avatarURL)

	model.CountryName = types.StringNull()
	model.ContactWithOffers = types.BoolNull()
	if a, ok := p.CoreAttributes[profileCoreCountryName]; ok {
		model.CountryName = profileRawToString(a.Value)
	}
	if a, ok := p.CoreAttributes[profileCoreContactWithOffers]; ok {
		model.ContactWithOffers = profileRawToBool(a.Value)
	}

	core, d := profileFlattenCoreAttributes(p.CoreAttributes)
	diags.Append(d...)
	model.CoreAttributes = core

	container, d := profileFlattenContainer(p.ApplicationContainer)
	diags.Append(d...)
	model.ApplicationContainer = container
	return diags
}
