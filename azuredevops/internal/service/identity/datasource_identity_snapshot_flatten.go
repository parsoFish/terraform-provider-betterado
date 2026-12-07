package identity

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
)

// identitySnapshotUUIDValidator rejects a string that is not a UUID.
type identitySnapshotUUIDValidator struct{}

func (identitySnapshotUUIDValidator) Description(_ context.Context) string {
	return "value must be a valid UUID"
}

func (v identitySnapshotUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (identitySnapshotUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID",
			fmt.Sprintf("%q is not a valid UUID: %v", req.ConfigValue.ValueString(), err))
	}
}

var (
	identitySnapshotStringListType = types.ListType{ElemType: types.StringType}

	identitySnapshotScopeAttrTypes = map[string]attr.Type{
		"id":                 types.StringType,
		"name":               types.StringType,
		"scope_type":         types.StringType,
		"local_scope_id":     types.StringType,
		"parent_id":          types.StringType,
		"securing_host_id":   types.StringType,
		"administrators":     types.StringType,
		"subject_descriptor": types.StringType,
		"is_active":          types.BoolType,
		"is_global":          types.BoolType,
	}

	identitySnapshotGroupAttrTypes = map[string]attr.Type{
		"id":                  types.StringType,
		"name":                types.StringType,
		"custom_display_name": types.StringType,
		"descriptor":          types.StringType,
		"subject_descriptor":  types.StringType,
		"social_descriptor":   types.StringType,
		"master_id":           types.StringType,
		"is_active":           types.BoolType,
		"is_container":        types.BoolType,
		"meta_type_id":        types.Int64Type,
		"resource_version":    types.Int64Type,
		"unique_user_id":      types.Int64Type,
		"member_ids":          identitySnapshotStringListType,
		"members":             identitySnapshotStringListType,
		"member_of":           identitySnapshotStringListType,
	}

	identitySnapshotMembershipAttrTypes = map[string]attr.Type{
		"queried_id": types.StringType,
		"id":         types.StringType,
		"descriptor": types.StringType,
		"active":     types.BoolType,
	}
)

func identitySnapshotString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func identitySnapshotUUID(u *uuid.UUID) types.String {
	if u == nil {
		return types.StringNull()
	}
	return types.StringValue(u.String())
}

func identitySnapshotBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func identitySnapshotInt(i *int) types.Int64 {
	if i == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*i))
}

// identitySnapshotStrings renders a list of strings; a nil list is an empty one.
func identitySnapshotStrings(values *[]string) (types.List, diag.Diagnostics) {
	elems := []attr.Value{}
	if values != nil {
		for _, v := range *values {
			elems = append(elems, types.StringValue(v))
		}
	}
	return types.ListValue(types.StringType, elems)
}

func identitySnapshotUUIDs(values *[]uuid.UUID) (types.List, diag.Diagnostics) {
	elems := []attr.Value{}
	if values != nil {
		for _, v := range *values {
			elems = append(elems, types.StringValue(v.String()))
		}
	}
	return types.ListValue(types.StringType, elems)
}

func flattenIdentitySnapshotScope(scope identity.IdentityScope) (attr.Value, diag.Diagnostics) {
	scopeType := types.StringNull()
	if scope.ScopeType != nil {
		scopeType = types.StringValue(string(*scope.ScopeType))
	}
	return types.ObjectValue(identitySnapshotScopeAttrTypes, map[string]attr.Value{
		"id":                 identitySnapshotUUID(scope.Id),
		"name":               identitySnapshotString(scope.Name),
		"scope_type":         scopeType,
		"local_scope_id":     identitySnapshotUUID(scope.LocalScopeId),
		"parent_id":          identitySnapshotUUID(scope.ParentId),
		"securing_host_id":   identitySnapshotUUID(scope.SecuringHostId),
		"administrators":     identitySnapshotString(scope.Administrators),
		"subject_descriptor": identitySnapshotString(scope.SubjectDescriptor),
		"is_active":          identitySnapshotBool(scope.IsActive),
		"is_global":          identitySnapshotBool(scope.IsGlobal),
	})
}

func flattenIdentitySnapshotGroup(group identity.Identity) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	memberIDs, d := identitySnapshotUUIDs(group.MemberIds)
	diags.Append(d...)
	members, d := identitySnapshotStrings(group.Members)
	diags.Append(d...)
	memberOf, d := identitySnapshotStrings(group.MemberOf)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	obj, d := types.ObjectValue(identitySnapshotGroupAttrTypes, map[string]attr.Value{
		"id":                  identitySnapshotUUID(group.Id),
		"name":                identitySnapshotString(group.ProviderDisplayName),
		"custom_display_name": identitySnapshotString(group.CustomDisplayName),
		"descriptor":          identitySnapshotString(group.Descriptor),
		"subject_descriptor":  identitySnapshotString(group.SubjectDescriptor),
		"social_descriptor":   identitySnapshotString(group.SocialDescriptor),
		"master_id":           identitySnapshotUUID(group.MasterId),
		"is_active":           identitySnapshotBool(group.IsActive),
		"is_container":        identitySnapshotBool(group.IsContainer),
		"meta_type_id":        identitySnapshotInt(group.MetaTypeId),
		"resource_version":    identitySnapshotInt(group.ResourceVersion),
		"unique_user_id":      identitySnapshotInt(group.UniqueUserId),
		"member_ids":          memberIDs,
		"members":             members,
		"member_of":           memberOf,
	})
	diags.Append(d...)
	return obj, diags
}

func flattenIdentitySnapshotMembership(m identity.GroupMembership) (attr.Value, diag.Diagnostics) {
	return types.ObjectValue(identitySnapshotMembershipAttrTypes, map[string]attr.Value{
		"queried_id": identitySnapshotUUID(m.QueriedId),
		"id":         identitySnapshotUUID(m.Id),
		"descriptor": identitySnapshotString(m.Descriptor),
		"active":     identitySnapshotBool(m.Active),
	})
}

// flattenIdentitySnapshot builds the data source state from the service's
// snapshot. Lists keep the order the service returned them in. requestedScopeID
// is the scope the caller asked for, kept exactly as configured: the state of
// a configured attribute must equal its config, whatever case the UUID is in.
func flattenIdentitySnapshot(_ context.Context, requestedScopeID string, snapshot *identity.IdentitySnapshot) (identitySnapshotDataSourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	state := identitySnapshotDataSourceModel{
		ID:      types.StringValue(requestedScopeID),
		ScopeID: types.StringValue(requestedScopeID),
	}

	scopes := []attr.Value{}
	if snapshot.Scopes != nil {
		for _, scope := range *snapshot.Scopes {
			v, d := flattenIdentitySnapshotScope(scope)
			diags.Append(d...)
			scopes = append(scopes, v)
		}
	}
	groups := []attr.Value{}
	if snapshot.Groups != nil {
		for _, group := range *snapshot.Groups {
			v, d := flattenIdentitySnapshotGroup(group)
			diags.Append(d...)
			groups = append(groups, v)
		}
	}
	memberships := []attr.Value{}
	if snapshot.Memberships != nil {
		for _, m := range *snapshot.Memberships {
			v, d := flattenIdentitySnapshotMembership(m)
			diags.Append(d...)
			memberships = append(memberships, v)
		}
	}
	if diags.HasError() {
		return state, diags
	}

	var d diag.Diagnostics
	state.Scopes, d = types.ListValue(types.ObjectType{AttrTypes: identitySnapshotScopeAttrTypes}, scopes)
	diags.Append(d...)
	state.Groups, d = types.ListValue(types.ObjectType{AttrTypes: identitySnapshotGroupAttrTypes}, groups)
	diags.Append(d...)
	state.Memberships, d = types.ListValue(types.ObjectType{AttrTypes: identitySnapshotMembershipAttrTypes}, memberships)
	diags.Append(d...)
	state.IdentityIDs, d = identitySnapshotUUIDs(snapshot.IdentityIds)
	diags.Append(d...)
	return state, diags
}
