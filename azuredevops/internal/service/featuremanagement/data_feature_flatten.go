package featuremanagement

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	featureDefinitionScopeObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"setting_scope": types.StringType,
		"user_scoped":   types.BoolType,
	}}
	featureDefinitionHandlerObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":       types.StringType,
		"properties": types.MapType{ElemType: types.StringType},
	}}
)

// featureDefinitionServiceHostList renders the accepted service hosts for a description.
func featureDefinitionServiceHostList() string {
	return strings.Join(client.FeatureManagementServiceHosts, ", ")
}

// featureDefinitionHostName is the service host a read goes to when the
// configuration leaves service_host unset.
func featureDefinitionHostName(host string) string {
	if host == "" {
		return client.FeatureManagementOrgHost
	}
	return host
}

// featureDefinitionClient picks the feature management client of a service
// host: the organisation client for the default host, a host-bound one otherwise.
func featureDefinitionClient(ctx context.Context, agg *client.AggregatedClient, host string) (featuremanagementapi.Client, error) {
	if host == "" || host == client.FeatureManagementOrgHost {
		if agg.FeatureManagementClient == nil {
			return nil, fmt.Errorf("the feature management client is not configured")
		}
		return agg.FeatureManagementClient, nil
	}
	if agg.FeatureManagementHostClient == nil {
		return nil, fmt.Errorf("service_host %q is not supported: no per-host client is configured", host)
	}
	return agg.FeatureManagementHostClient(ctx, host)
}

// isFeatureDefinitionNotFound reports whether err is the SDK's wrapped 404.
func isFeatureDefinitionNotFound(err error) bool {
	var status *int
	switch e := err.(type) {
	case azuredevops.WrappedError:
		status = e.StatusCode
	case *azuredevops.WrappedError:
		status = e.StatusCode
	}
	return status != nil && *status == 404
}

// flattenFeatureDefinition builds the data source model from an API definition.
// Absent text and number fields are null, absent booleans false, absent
// collections empty.
func flattenFeatureDefinition(ctx context.Context, f *featuremanagementapi.ContributedFeature, featureID string, serviceHost types.String) (featureDefinitionDataModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	model := featureDefinitionDataModel{
		ID:             types.StringValue(featureID),
		FeatureID:      types.StringValue(featureID),
		ServiceHost:    serviceHost,
		Name:           featureDefinitionOptionalString(f.Name),
		Description:    featureDefinitionOptionalString(f.Description),
		DefaultState:   types.BoolValue(f.DefaultState != nil && *f.DefaultState),
		IncludeAsClaim: types.BoolValue(f.IncludeAsClaim != nil && *f.IncludeAsClaim),
		Order:          types.Int64Null(),
	}
	if f.Id != nil && *f.Id != "" {
		model.ID = types.StringValue(*f.Id)
	}
	if f.Order != nil {
		model.Order = types.Int64Value(int64(*f.Order))
	}
	model.ServiceInstanceType = types.StringNull()
	if f.ServiceInstanceType != nil {
		model.ServiceInstanceType = types.StringValue(f.ServiceInstanceType.String())
	}

	tags := []string{}
	if f.Tags != nil {
		tags = *f.Tags
	}
	tagList, d := types.ListValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)
	model.Tags = tagList

	scopes := make([]attr.Value, 0)
	if f.Scopes != nil {
		for _, s := range *f.Scopes {
			settingScope := types.StringNull()
			if s.SettingScope != nil {
				settingScope = types.StringValue(*s.SettingScope)
			}
			obj, d := types.ObjectValue(featureDefinitionScopeObjectType.AttrTypes, map[string]attr.Value{
				"setting_scope": settingScope,
				"user_scoped":   types.BoolValue(s.UserScoped != nil && *s.UserScoped),
			})
			diags.Append(d...)
			scopes = append(scopes, obj)
		}
	}
	model.Scopes, d = types.ListValue(featureDefinitionScopeObjectType, scopes)
	diags.Append(d...)

	var props map[string]interface{}
	if f.FeatureProperties != nil {
		props = *f.FeatureProperties
	}
	model.FeatureProperties, d = featureDefinitionJSONMap(props)
	diags.Append(d...)

	var defaultRules, overrideRules, listeners []featureDefinitionHandler
	if f.DefaultValueRules != nil {
		for _, r := range *f.DefaultValueRules {
			defaultRules = append(defaultRules, featureDefinitionHandler{Name: r.Name, Properties: r.Properties})
		}
	}
	if f.OverrideRules != nil {
		for _, r := range *f.OverrideRules {
			overrideRules = append(overrideRules, featureDefinitionHandler{Name: r.Name, Properties: r.Properties})
		}
	}
	if f.FeatureStateChangedListeners != nil {
		for _, l := range *f.FeatureStateChangedListeners {
			listeners = append(listeners, featureDefinitionHandler{Name: l.Name, Properties: l.Properties})
		}
	}
	model.DefaultValueRules, d = featureDefinitionHandlerList(defaultRules)
	diags.Append(d...)
	model.OverrideRules, d = featureDefinitionHandlerList(overrideRules)
	diags.Append(d...)
	model.FeatureStateChangedListeners, d = featureDefinitionHandlerList(listeners)
	diags.Append(d...)

	return model, diags
}

// featureDefinitionHandler is the common shape of a rule or a listener.
type featureDefinitionHandler struct {
	Name       *string
	Properties *map[string]interface{}
}

func featureDefinitionOptionalString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func featureDefinitionHandlerList(handlers []featureDefinitionHandler) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := make([]attr.Value, 0, len(handlers))
	for _, h := range handlers {
		var props map[string]interface{}
		if h.Properties != nil {
			props = *h.Properties
		}
		propMap, d := featureDefinitionJSONMap(props)
		diags.Append(d...)
		obj, d := types.ObjectValue(featureDefinitionHandlerObjectType.AttrTypes, map[string]attr.Value{
			"name":       featureDefinitionOptionalString(h.Name),
			"properties": propMap,
		})
		diags.Append(d...)
		values = append(values, obj)
	}
	list, d := types.ListValue(featureDefinitionHandlerObjectType, values)
	diags.Append(d...)
	return list, diags
}

// featureDefinitionJSONMap turns an opaque property bag into a map of JSON-encoded strings.
func featureDefinitionJSONMap(props map[string]interface{}) (types.Map, diag.Diagnostics) {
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
