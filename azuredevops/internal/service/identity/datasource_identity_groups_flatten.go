package identity

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
)

// identityGroupsPropertyValueKey is the key under which the identity service
// wraps every property-bag entry: {"$type": "System.String", "$value": "..."}.
const identityGroupsPropertyValueKey = "$value"

// identityGroupItemAttrTypes defines the attribute types for each group item in the set.
var identityGroupItemAttrTypes = map[string]attr.Type{
	"id":                  types.StringType,
	"name":                types.StringType,
	"descriptor":          types.StringType,
	"subject_descriptor":  types.StringType,
	"is_active":           types.BoolType,
	"is_container":        types.BoolType,
	"custom_display_name": types.StringType,
	"master_id":           types.StringType,
	"member_ids":          types.ListType{ElemType: types.StringType},
	"member_of":           types.ListType{ElemType: types.StringType},
	"members":             types.ListType{ElemType: types.StringType},
	"meta_type_id":        types.Int64Type,
	"properties":          types.MapType{ElemType: types.StringType},
	"resource_version":    types.Int64Type,
	"social_descriptor":   types.StringType,
	"unique_user_id":      types.Int64Type,
}

// identityGroupItemModel represents one group entry in the groups set.
type identityGroupItemModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Descriptor        types.String `tfsdk:"descriptor"`
	SubjectDescriptor types.String `tfsdk:"subject_descriptor"`
	IsActive          types.Bool   `tfsdk:"is_active"`
	IsContainer       types.Bool   `tfsdk:"is_container"`
	CustomDisplayName types.String `tfsdk:"custom_display_name"`
	MasterID          types.String `tfsdk:"master_id"`
	MemberIDs         types.List   `tfsdk:"member_ids"`
	MemberOf          types.List   `tfsdk:"member_of"`
	Members           types.List   `tfsdk:"members"`
	MetaTypeID        types.Int64  `tfsdk:"meta_type_id"`
	Properties        types.Map    `tfsdk:"properties"`
	ResourceVersion   types.Int64  `tfsdk:"resource_version"`
	SocialDescriptor  types.String `tfsdk:"social_descriptor"`
	UniqueUserID      types.Int64  `tfsdk:"unique_user_id"`
}

// identityGroupsStringOrEmpty keeps the original contract of the four
// attributes that predate the rest: a missing value is the empty string.
func identityGroupsStringOrEmpty(v *string) types.String {
	if v == nil {
		return types.StringValue("")
	}
	return types.StringValue(*v)
}

// identityGroupsStringOrNull maps a missing optional value to null.
func identityGroupsStringOrNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func identityGroupsBoolOrNull(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

func identityGroupsIntOrNull(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// identityGroupsStringList turns an optional slice into a list: nil is null
// (the service did not return the field), an empty slice is an empty list.
func identityGroupsStringList(ctx context.Context, values *[]string) (types.List, diag.Diagnostics) {
	if values == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(ctx, types.StringType, *values)
}

// identityGroupsProperties flattens the identity property bag to map(string).
// Every entry arrives as {"$type": ..., "$value": ...}; the value is exposed
// as a string whatever its wire type, and an entry that is not wrapped is
// exposed as it is. An unexpected shape of the bag is an error, not a panic.
func identityGroupsProperties(ctx context.Context, bag interface{}) (types.Map, diag.Diagnostics) {
	if bag == nil {
		return types.MapNull(types.StringType), nil
	}
	entries, ok := bag.(map[string]interface{})
	if !ok {
		var diags diag.Diagnostics
		diags.AddError("Unexpected identity properties",
			fmt.Sprintf("Expected the identity property bag to be an object, got %T", bag))
		return types.MapNull(types.StringType), diags
	}
	flat := make(map[string]string, len(entries))
	for name, entry := range entries {
		value := entry
		if wrapped, isWrapped := entry.(map[string]interface{}); isWrapped {
			value = wrapped[identityGroupsPropertyValueKey]
		}
		text, err := identityGroupsPropertyText(value)
		if err != nil {
			var diags diag.Diagnostics
			diags.AddError("Unexpected identity property",
				fmt.Sprintf("Property %q of the identity cannot be rendered as a string: %v", name, err))
			return types.MapNull(types.StringType), diags
		}
		flat[name] = text
	}
	return types.MapValueFrom(ctx, types.StringType, flat)
}

func identityGroupsPropertyText(value interface{}) (string, error) {
	switch v := value.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		return string(encoded), nil
	}
}

// identityGroupsItemFlatten maps one identity returned by the service to the item
// model of the groups set.
func identityGroupsItemFlatten(ctx context.Context, grp identity.Identity) (identityGroupItemModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	item := identityGroupItemModel{
		Name:              identityGroupsStringOrEmpty(grp.ProviderDisplayName),
		Descriptor:        identityGroupsStringOrEmpty(grp.Descriptor),
		SubjectDescriptor: identityGroupsStringOrEmpty(grp.SubjectDescriptor),
		IsActive:          identityGroupsBoolOrNull(grp.IsActive),
		IsContainer:       identityGroupsBoolOrNull(grp.IsContainer),
		CustomDisplayName: identityGroupsStringOrNull(grp.CustomDisplayName),
		MetaTypeID:        identityGroupsIntOrNull(grp.MetaTypeId),
		ResourceVersion:   identityGroupsIntOrNull(grp.ResourceVersion),
		SocialDescriptor:  identityGroupsStringOrNull(grp.SocialDescriptor),
		UniqueUserID:      identityGroupsIntOrNull(grp.UniqueUserId),
	}
	item.ID = types.StringValue("")
	if grp.Id != nil {
		item.ID = types.StringValue(grp.Id.String())
	}
	item.MasterID = types.StringNull()
	if grp.MasterId != nil {
		item.MasterID = types.StringValue(grp.MasterId.String())
	}

	item.MemberIDs = types.ListNull(types.StringType)
	if grp.MemberIds != nil {
		ids := make([]string, 0, len(*grp.MemberIds))
		for _, id := range *grp.MemberIds {
			ids = append(ids, id.String())
		}
		var d diag.Diagnostics
		item.MemberIDs, d = types.ListValueFrom(ctx, types.StringType, ids)
		diags.Append(d...)
	}
	var d diag.Diagnostics
	item.MemberOf, d = identityGroupsStringList(ctx, grp.MemberOf)
	diags.Append(d...)
	item.Members, d = identityGroupsStringList(ctx, grp.Members)
	diags.Append(d...)
	item.Properties, d = identityGroupsProperties(ctx, grp.Properties)
	diags.Append(d...)
	return item, diags
}

// identityGroupsJoinProperties renders the properties filter the way the
// service takes it: a comma separated list of names, or "*".
func identityGroupsJoinProperties(names []string) *string {
	if len(names) == 0 {
		return nil
	}
	joined := strings.Join(names, ",")
	return &joined
}

// identityGroupsFillFromListing completes an identity returned by ReadIdentities
// with what the group listing already said about it. The lookup by id leaves out
// masterId, customDisplayName, socialDescriptor and uniqueUserId on groups that
// the listing returns, so a field the lookup left empty is taken from the listing;
// a field the lookup returned is never replaced. Membership is not completed:
// it belongs to the lookup, which is the call that honours query_membership.
func identityGroupsFillFromListing(read identity.Identity, listed identity.Identity) identity.Identity {
	filled := read
	if filled.MasterId == nil {
		filled.MasterId = listed.MasterId
	}
	if filled.CustomDisplayName == nil {
		filled.CustomDisplayName = listed.CustomDisplayName
	}
	if filled.SocialDescriptor == nil {
		filled.SocialDescriptor = listed.SocialDescriptor
	}
	if filled.UniqueUserId == nil {
		filled.UniqueUserId = listed.UniqueUserId
	}
	if filled.IsActive == nil {
		filled.IsActive = listed.IsActive
	}
	if filled.IsContainer == nil {
		filled.IsContainer = listed.IsContainer
	}
	if filled.MetaTypeId == nil {
		filled.MetaTypeId = listed.MetaTypeId
	}
	if filled.ResourceVersion == nil {
		filled.ResourceVersion = listed.ResourceVersion
	}
	if filled.Properties == nil {
		filled.Properties = listed.Properties
	}
	return filled
}
