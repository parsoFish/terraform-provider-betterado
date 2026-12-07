package location

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
)

var (
	connectionDataStringList = types.ListType{ElemType: types.StringType}

	connectionDataIdentityTypes = map[string]attr.Type{
		"id":                  types.StringType,
		"descriptor":          types.StringType,
		"custom_display_name": types.StringType,
		"is_active":           types.BoolType,
		"is_container":        types.BoolType,
		"master_id":           types.StringType,
		"member_ids":          connectionDataStringList,
		"member_of":           connectionDataStringList,
		"members":             connectionDataStringList,
		"meta_type_id":        types.Int64Type,

		"properties":            types.MapType{ElemType: types.StringType},
		"provider_display_name": types.StringType,
		"resource_version":      types.Int64Type,
		"social_descriptor":     types.StringType,
		"subject_descriptor":    types.StringType,
		"unique_user_id":        types.Int64Type,
	}

	connectionDataAccessMappingTypes = map[string]attr.Type{
		"access_point":      types.StringType,
		"display_name":      types.StringType,
		"moniker":           types.StringType,
		"service_owner":     types.StringType,
		"virtual_directory": types.StringType,
	}

	connectionDataLocationTypes = map[string]attr.Type{
		"access_mappings":                types.ListType{ElemType: types.ObjectType{AttrTypes: connectionDataAccessMappingTypes}},
		"default_access_mapping_moniker": types.StringType,
		"last_change_id64":               types.Int64Type,
		"service_owner":                  types.StringType,
		"service_definitions":            types.ListType{ElemType: types.ObjectType{AttrTypes: serviceDefinitionObjectTypes}},
	}
)

// flattenConnectionData builds the data source state from the service response.
// The two input attributes are echoed from config.
func flattenConnectionData(ctx context.Context, data *location.ConnectionData, config connectionDataModel) (connectionDataModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	instanceID := types.StringPointerValue(connectionDataUUIDString(data.InstanceId))
	state := connectionDataModel{
		ID:                              instanceID,
		ConnectOptions:                  config.ConnectOptions,
		LastChangeID64:                  config.LastChangeID64,
		InstanceID:                      instanceID,
		DeploymentID:                    types.StringPointerValue(connectionDataUUIDString(data.DeploymentId)),
		WebApplicationRelativeDirectory: types.StringPointerValue(data.WebApplicationRelativeDirectory),
		LastUserAccess:                  types.StringNull(),
		DeploymentType:                  types.StringNull(),
	}
	if data.DeploymentType != nil {
		state.DeploymentType = types.StringValue(string(*data.DeploymentType))
	}
	if data.LastUserAccess != nil {
		state.LastUserAccess = types.StringValue(data.LastUserAccess.Time.UTC().Format(time.RFC3339Nano))
	}
	if state.ID.IsNull() {
		// A data source needs a non-null id; fall back to the deployment id.
		state.ID = state.DeploymentID
	}

	var d diag.Diagnostics
	state.AuthenticatedUser, d = flattenConnectionDataIdentity(ctx, data.AuthenticatedUser)
	diags.Append(d...)
	state.AuthorizedUser, d = flattenConnectionDataIdentity(ctx, data.AuthorizedUser)
	diags.Append(d...)
	state.LocationServiceData, d = flattenConnectionDataLocation(ctx, data.LocationServiceData)
	diags.Append(d...)
	return state, diags
}

func flattenConnectionDataIdentity(ctx context.Context, in *identity.Identity) (types.Object, diag.Diagnostics) {
	if in == nil {
		return types.ObjectNull(connectionDataIdentityTypes), nil
	}
	var diags diag.Diagnostics
	lists := map[string]types.List{}
	for name, src := range map[string]*[]string{"member_of": in.MemberOf, "members": in.Members} {
		l, d := connectionDataStringsList(ctx, src)
		diags.Append(d...)
		lists[name] = l
	}
	var memberIDs *[]string
	if in.MemberIds != nil {
		ids := make([]string, 0, len(*in.MemberIds))
		for _, id := range *in.MemberIds {
			ids = append(ids, id.String())
		}
		memberIDs = &ids
	}
	idList, d := connectionDataStringsList(ctx, memberIDs)
	diags.Append(d...)

	metaTypeID := connectionDataIntValue(in.MetaTypeId)
	properties := types.MapNull(types.StringType)
	if _, isBag := in.Properties.(map[string]interface{}); isBag {
		p, d := types.MapValueFrom(ctx, types.StringType, serviceDefinitionProperties(in.Properties))
		diags.Append(d...)
		properties = p
	}
	obj, d := types.ObjectValue(connectionDataIdentityTypes, map[string]attr.Value{
		"id":                  types.StringPointerValue(connectionDataUUIDString(in.Id)),
		"descriptor":          types.StringPointerValue(in.Descriptor),
		"custom_display_name": types.StringPointerValue(in.CustomDisplayName),
		"is_active":           types.BoolPointerValue(in.IsActive),
		"is_container":        types.BoolPointerValue(in.IsContainer),
		"master_id":           types.StringPointerValue(connectionDataUUIDString(in.MasterId)),
		"member_ids":          idList,
		"member_of":           lists["member_of"],
		"members":             lists["members"],
		"meta_type_id":        metaTypeID,

		"properties":            properties,
		"provider_display_name": types.StringPointerValue(in.ProviderDisplayName),
		"resource_version":      connectionDataIntValue(in.ResourceVersion),
		"social_descriptor":     types.StringPointerValue(in.SocialDescriptor),
		"subject_descriptor":    types.StringPointerValue(in.SubjectDescriptor),
		"unique_user_id":        connectionDataIntValue(in.UniqueUserId),
	})
	diags.Append(d...)
	return obj, diags
}

func flattenConnectionDataLocation(ctx context.Context, in *location.LocationServiceData) (types.Object, diag.Diagnostics) {
	if in == nil {
		return types.ObjectNull(connectionDataLocationTypes), nil
	}
	var diags diag.Diagnostics
	mappingType := types.ObjectType{AttrTypes: connectionDataAccessMappingTypes}
	mappings := types.ListNull(mappingType)
	if in.AccessMappings != nil {
		elems := make([]attr.Value, 0, len(*in.AccessMappings))
		for _, m := range *in.AccessMappings {
			obj, d := types.ObjectValue(connectionDataAccessMappingTypes, map[string]attr.Value{
				"access_point":      types.StringPointerValue(m.AccessPoint),
				"display_name":      types.StringPointerValue(m.DisplayName),
				"moniker":           types.StringPointerValue(m.Moniker),
				"service_owner":     types.StringPointerValue(connectionDataUUIDString(m.ServiceOwner)),
				"virtual_directory": types.StringPointerValue(m.VirtualDirectory),
			})
			diags.Append(d...)
			elems = append(elems, obj)
		}
		l, d := types.ListValue(mappingType, elems)
		diags.Append(d...)
		mappings = l
	}

	changeID := types.Int64Null()
	if in.LastChangeId64 != nil {
		if *in.LastChangeId64 > math.MaxInt64 {
			diags.AddError("reading connection data", fmt.Sprintf("the last change id %d does not fit a 64-bit signed integer", *in.LastChangeId64))
			return types.ObjectNull(connectionDataLocationTypes), diags
		}
		changeID = types.Int64Value(int64(*in.LastChangeId64)) //nolint:gosec // bounded above
	}
	definitions := types.ListNull(types.ObjectType{AttrTypes: serviceDefinitionObjectTypes})
	if in.ServiceDefinitions != nil {
		l, d := serviceDefinitionDSItems(ctx, *in.ServiceDefinitions)
		diags.Append(d...)
		definitions = l
	}
	obj, d := types.ObjectValue(connectionDataLocationTypes, map[string]attr.Value{
		"access_mappings":                mappings,
		"default_access_mapping_moniker": types.StringPointerValue(in.DefaultAccessMappingMoniker),
		"last_change_id64":               changeID,
		"service_owner":                  types.StringPointerValue(connectionDataUUIDString(in.ServiceOwner)),
		"service_definitions":            definitions,
	})
	diags.Append(d...)
	return obj, diags
}

// connectionDataIntValue maps an optional int to an Int64 value, null when the
// service omitted it.
func connectionDataIntValue(in *int) types.Int64 {
	if in == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*in))
}

// connectionDataStringsList maps an optional string slice to a list, null when
// the service omitted the field.
func connectionDataStringsList(ctx context.Context, in *[]string) (types.List, diag.Diagnostics) {
	if in == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(ctx, types.StringType, *in)
}

func connectionDataUUIDString(in *uuid.UUID) *string {
	if in == nil {
		return nil
	}
	s := in.String()
	return &s
}
