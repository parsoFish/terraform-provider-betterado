package featuremanagement

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
)

var (
	featuresListScopeObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"setting_scope": types.StringType,
		"user_scoped":   types.BoolType,
	}}
	featuresListHandlerObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":       types.StringType,
		"properties": types.MapType{ElemType: types.StringType},
	}}
	featuresListItemObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"feature_id":                      types.StringType,
		"name":                            types.StringType,
		"description":                     types.StringType,
		"default_state":                   types.BoolType,
		"scopes":                          types.ListType{ElemType: featuresListScopeObjectType},
		"tags":                            types.ListType{ElemType: types.StringType},
		"order":                           types.Int64Type,
		"include_as_claim":                types.BoolType,
		"feature_properties":              types.MapType{ElemType: types.StringType},
		"default_value_rules":             types.ListType{ElemType: featuresListHandlerObjectType},
		"override_rules":                  types.ListType{ElemType: featuresListHandlerObjectType},
		"feature_state_changed_listeners": types.ListType{ElemType: featuresListHandlerObjectType},
		"service_instance_type":           types.StringType,
	}}
)

// featuresListHandler is the common shape of a rule or a listener.
type featuresListHandler struct {
	Name       *string
	Properties *map[string]interface{}
}

// flattenFeaturesList builds the features list of the data source from the API
// definitions, ordered by feature id so the plan is stable. Absent text and
// number fields are null, absent booleans false, absent collections empty.
func flattenFeaturesList(ctx context.Context, features []featuremanagementapi.ContributedFeature) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics

	ordered := make([]featuremanagementapi.ContributedFeature, len(features))
	copy(ordered, features)
	sort.SliceStable(ordered, func(i, j int) bool {
		return featuresListString(ordered[i].Id) < featuresListString(ordered[j].Id)
	})

	items := make([]attr.Value, 0, len(ordered))
	for i := range ordered {
		item, d := flattenFeaturesListItem(ctx, &ordered[i])
		diags.Append(d...)
		items = append(items, item)
	}
	list, d := types.ListValue(featuresListItemObjectType, items)
	diags.Append(d...)
	return list, diags
}

func flattenFeaturesListItem(ctx context.Context, f *featuremanagementapi.ContributedFeature) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	order := types.Int64Null()
	if f.Order != nil {
		order = types.Int64Value(int64(*f.Order))
	}
	instanceType := types.StringNull()
	if f.ServiceInstanceType != nil {
		instanceType = types.StringValue(f.ServiceInstanceType.String())
	}

	tags := []string{}
	if f.Tags != nil {
		tags = *f.Tags
	}
	tagList, d := types.ListValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)

	scopes := make([]attr.Value, 0)
	if f.Scopes != nil {
		for _, s := range *f.Scopes {
			obj, d := types.ObjectValue(featuresListScopeObjectType.AttrTypes, map[string]attr.Value{
				"setting_scope": featuresListOptionalString(s.SettingScope),
				"user_scoped":   types.BoolValue(s.UserScoped != nil && *s.UserScoped),
			})
			diags.Append(d...)
			scopes = append(scopes, obj)
		}
	}
	scopeList, d := types.ListValue(featuresListScopeObjectType, scopes)
	diags.Append(d...)

	var props map[string]interface{}
	if f.FeatureProperties != nil {
		props = *f.FeatureProperties
	}
	propMap, d := featuresListJSONMap(props)
	diags.Append(d...)

	var defaultRules, overrideRules, listeners []featuresListHandler
	if f.DefaultValueRules != nil {
		for _, r := range *f.DefaultValueRules {
			defaultRules = append(defaultRules, featuresListHandler{Name: r.Name, Properties: r.Properties})
		}
	}
	if f.OverrideRules != nil {
		for _, r := range *f.OverrideRules {
			overrideRules = append(overrideRules, featuresListHandler{Name: r.Name, Properties: r.Properties})
		}
	}
	if f.FeatureStateChangedListeners != nil {
		for _, l := range *f.FeatureStateChangedListeners {
			listeners = append(listeners, featuresListHandler{Name: l.Name, Properties: l.Properties})
		}
	}
	defaultRuleList, d := featuresListHandlerList(defaultRules)
	diags.Append(d...)
	overrideRuleList, d := featuresListHandlerList(overrideRules)
	diags.Append(d...)
	listenerList, d := featuresListHandlerList(listeners)
	diags.Append(d...)

	obj, d := types.ObjectValue(featuresListItemObjectType.AttrTypes, map[string]attr.Value{
		"feature_id":                      types.StringValue(featuresListString(f.Id)),
		"name":                            featuresListOptionalString(f.Name),
		"description":                     featuresListOptionalString(f.Description),
		"default_state":                   types.BoolValue(f.DefaultState != nil && *f.DefaultState),
		"scopes":                          scopeList,
		"tags":                            tagList,
		"order":                           order,
		"include_as_claim":                types.BoolValue(f.IncludeAsClaim != nil && *f.IncludeAsClaim),
		"feature_properties":              propMap,
		"default_value_rules":             defaultRuleList,
		"override_rules":                  overrideRuleList,
		"feature_state_changed_listeners": listenerList,
		"service_instance_type":           instanceType,
	})
	diags.Append(d...)
	return obj, diags
}

func featuresListString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func featuresListOptionalString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func featuresListHandlerList(handlers []featuresListHandler) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := make([]attr.Value, 0, len(handlers))
	for _, h := range handlers {
		var props map[string]interface{}
		if h.Properties != nil {
			props = *h.Properties
		}
		propMap, d := featuresListJSONMap(props)
		diags.Append(d...)
		obj, d := types.ObjectValue(featuresListHandlerObjectType.AttrTypes, map[string]attr.Value{
			"name":       featuresListOptionalString(h.Name),
			"properties": propMap,
		})
		diags.Append(d...)
		values = append(values, obj)
	}
	list, d := types.ListValue(featuresListHandlerObjectType, values)
	diags.Append(d...)
	return list, diags
}

// featuresListJSONMap turns an opaque property bag into a map of JSON-encoded strings.
func featuresListJSONMap(props map[string]interface{}) (types.Map, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := make(map[string]attr.Value, len(props))
	for k, v := range props {
		encoded, err := json.Marshal(v)
		if err != nil {
			diags.AddError("Error encoding feature property", fmt.Sprintf("property %q cannot be JSON-encoded: %s", k, err))
			continue
		}
		values[k] = types.StringValue(string(encoded))
	}
	m, d := types.MapValue(types.StringType, values)
	diags.Append(d...)
	return m, diags
}
