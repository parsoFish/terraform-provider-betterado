package identity

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
)

func identitiesOptString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func identitiesOptUUID(u *uuid.UUID) types.String {
	if u == nil {
		return types.StringNull()
	}
	return types.StringValue(u.String())
}

func identitiesOptBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func identitiesOptInt(i *int) types.Int64 {
	if i == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*i))
}

func identitiesStringSet(values []string) (types.Set, diag.Diagnostics) {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValue(types.StringType, elems)
}

// identitiesPropertyValue renders one identity property. The service sends
// each property as {"$type": ..., "$value": ...}; the value is rendered as a
// string, and a property in any other shape is rendered as its JSON.
func identitiesPropertyValue(raw interface{}) string {
	if obj, ok := raw.(map[string]interface{}); ok {
		if v, has := obj["$value"]; has {
			switch typed := v.(type) {
			case string:
				return typed
			case nil:
				return ""
			default:
				return fmt.Sprint(typed)
			}
		}
	}
	if s, ok := raw.(string); ok {
		return s
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return fmt.Sprint(raw)
	}
	return string(encoded)
}

func identitiesPropertiesMap(properties interface{}) (types.Map, diag.Diagnostics) {
	raw, ok := properties.(map[string]interface{})
	if !ok || len(raw) == 0 {
		return types.MapValue(types.StringType, map[string]attr.Value{})
	}
	elems := make(map[string]attr.Value, len(raw))
	for name, value := range raw {
		elems[name] = types.StringValue(identitiesPropertyValue(value))
	}
	return types.MapValue(types.StringType, elems)
}

// identitiesIsEmpty reports a result element the service returns for a key
// that matches no identity (all fields absent).
func identitiesIsEmpty(i identity.Identity) bool {
	return i.Id == nil && i.Descriptor == nil && i.SubjectDescriptor == nil && i.SocialDescriptor == nil
}

// flattenIdentitiesItems maps the batch response to state, ordered by id so the
// result does not depend on the order the service answers in. Elements for keys
// that match no identity are dropped.
func flattenIdentitiesItems(_ context.Context, found *[]identity.Identity) ([]identitiesItemModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	items := make([]identitiesItemModel, 0)
	if found == nil {
		return items, diags
	}

	sorted := make([]identity.Identity, 0, len(*found))
	for _, i := range *found {
		if !identitiesIsEmpty(i) {
			sorted = append(sorted, i)
		}
	}
	sort.SliceStable(sorted, func(a, b int) bool {
		return identitiesSortKey(sorted[a]) < identitiesSortKey(sorted[b])
	})

	for _, i := range sorted {
		memberIDs := make([]string, 0)
		if i.MemberIds != nil {
			for _, id := range *i.MemberIds {
				memberIDs = append(memberIDs, id.String())
			}
		}
		var memberOf, members []string
		if i.MemberOf != nil {
			memberOf = *i.MemberOf
		}
		if i.Members != nil {
			members = *i.Members
		}

		idSet, d := identitiesStringSet(memberIDs)
		diags.Append(d...)
		ofSet, d := identitiesStringSet(memberOf)
		diags.Append(d...)
		memSet, d := identitiesStringSet(members)
		diags.Append(d...)
		props, d := identitiesPropertiesMap(i.Properties)
		diags.Append(d...)

		items = append(items, identitiesItemModel{
			ID:                  identitiesOptUUID(i.Id),
			Descriptor:          identitiesOptString(i.Descriptor),
			SubjectDescriptor:   identitiesOptString(i.SubjectDescriptor),
			SocialDescriptor:    identitiesOptString(i.SocialDescriptor),
			ProviderDisplayName: identitiesOptString(i.ProviderDisplayName),
			CustomDisplayName:   identitiesOptString(i.CustomDisplayName),
			IsActive:            identitiesOptBool(i.IsActive),
			IsContainer:         identitiesOptBool(i.IsContainer),
			MasterID:            identitiesOptUUID(i.MasterId),
			MetaTypeID:          identitiesOptInt(i.MetaTypeId),
			ResourceVersion:     identitiesOptInt(i.ResourceVersion),
			UniqueUserID:        identitiesOptInt(i.UniqueUserId),
			MemberIDs:           idSet,
			MemberOf:            ofSet,
			Members:             memSet,
			Properties:          props,
		})
	}
	return items, diags
}

func identitiesSortKey(i identity.Identity) string {
	if i.Id != nil {
		return i.Id.String()
	}
	if i.Descriptor != nil {
		return *i.Descriptor
	}
	return ""
}
