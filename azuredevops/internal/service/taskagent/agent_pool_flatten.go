package taskagent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// Values the API accepts and round-trips for the pool "options" flag set. The
// service stores the flags as a comma separated list and reads it back as
// "singleUseAgents, preserveAgentOnJobFailure"; preserveAgentOnJobFailure on its
// own is silently dropped to "none", and elasticPool is owned by an elastic pool.
const (
	agentPoolOptionsNone              = "none"
	agentPoolOptionsSingleUse         = "singleUseAgents"
	agentPoolOptionsSingleUsePreserve = "singleUseAgents, preserveAgentOnJobFailure"
)

// agentPoolWritableOptions lists the options values the resource accepts.
var agentPoolWritableOptions = []string{
	agentPoolOptionsNone,
	agentPoolOptionsSingleUse,
	agentPoolOptionsSingleUsePreserve,
}

// agentPoolPoolTypes lists the pool types the API knows, in the case it returns them.
var agentPoolPoolTypes = []string{
	string(taskagent.TaskAgentPoolTypeValues.Automation),
	string(taskagent.TaskAgentPoolTypeValues.Deployment),
}

// agentPoolIdentityAttrTypes is the object type of the owner and created_by attributes.
var agentPoolIdentityAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
	"descriptor":   types.StringType,
}

// agentPoolComputed holds the server-computed attributes shared by the resource
// and the data source.
type agentPoolComputed struct {
	AgentCloudID types.Int64
	AutoSize     types.Bool
	Options      types.String
	Owner        types.Object
	CreatedBy    types.Object
	CreatedOn    types.String
	IsHosted     types.Bool
	IsLegacy     types.Bool
	Size         types.Int64
	TargetSize   types.Int64
	Scope        types.String
	Properties   types.Map
}

// flattenAgentPoolComputed converts the pool fields beyond the original five.
func flattenAgentPoolComputed(pool *taskagent.TaskAgentPool) (agentPoolComputed, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := agentPoolComputed{
		AgentCloudID: int64Ptr(pool.AgentCloudId),
		AutoSize:     boolPtr(pool.AutoSize),
		Options:      types.StringNull(),
		CreatedOn:    types.StringNull(),
		IsHosted:     boolPtr(pool.IsHosted),
		IsLegacy:     boolPtr(pool.IsLegacy),
		Size:         int64Ptr(pool.Size),
		TargetSize:   int64Ptr(pool.TargetSize),
		Scope:        types.StringNull(),
	}
	if pool.Options != nil {
		out.Options = types.StringValue(string(*pool.Options))
	}
	if pool.CreatedOn != nil {
		out.CreatedOn = types.StringValue(pool.CreatedOn.Time.UTC().Format(time.RFC3339))
	}
	if pool.Scope != nil {
		out.Scope = types.StringValue(pool.Scope.String())
	}

	var d diag.Diagnostics
	out.Owner, d = flattenAgentPoolIdentity(pool.Owner)
	diags.Append(d...)
	out.CreatedBy, d = flattenAgentPoolIdentity(pool.CreatedBy)
	diags.Append(d...)
	out.Properties, d = flattenAgentPoolProperties(pool.Properties)
	diags.Append(d...)
	return out, diags
}

func int64Ptr(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func boolPtr(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

func stringPtr(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// flattenAgentPoolIdentity converts an identity reference; a missing one is null.
func flattenAgentPoolIdentity(ref *webapi.IdentityRef) (types.Object, diag.Diagnostics) {
	if ref == nil {
		return types.ObjectNull(agentPoolIdentityAttrTypes), nil
	}
	return types.ObjectValue(agentPoolIdentityAttrTypes, map[string]attr.Value{
		"id":           stringPtr(ref.Id),
		"display_name": stringPtr(ref.DisplayName),
		"unique_name":  stringPtr(ref.UniqueName),
		"descriptor":   stringPtr(ref.Descriptor),
	})
}

// flattenAgentPoolProperties converts the server-managed property bag into a
// string map. Typed entries ({"$type": ..., "$value": x}) yield their value;
// anything else is rendered as JSON. A pool with no bag yields an empty map.
func flattenAgentPoolProperties(raw interface{}) (types.Map, diag.Diagnostics) {
	values := map[string]attr.Value{}
	bag, ok := raw.(map[string]interface{})
	if !ok && raw != nil {
		return types.MapNull(types.StringType), diagError("Unexpected agent pool properties",
			fmt.Sprintf("expected a JSON object for the agent pool properties, got %T", raw))
	}
	keys := make([]string, 0, len(bag))
	for k := range bag {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if len(k) > 0 && k[0] == '$' {
			continue // bag metadata ($type, $count), not a property
		}
		text, err := propertyText(bag[k])
		if err != nil {
			return types.MapNull(types.StringType), diagError("Unexpected agent pool property",
				fmt.Sprintf("property %q: %v", k, err))
		}
		values[k] = types.StringValue(text)
	}
	return types.MapValue(types.StringType, values)
}

func propertyText(v interface{}) (string, error) {
	if typed, ok := v.(map[string]interface{}); ok {
		if inner, found := typed["$value"]; found {
			v = inner
		}
	}
	switch t := v.(type) {
	case string:
		return t, nil
	case bool:
		return strconv.FormatBool(t), nil
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
}

func diagError(summary, detail string) diag.Diagnostics {
	var d diag.Diagnostics
	d.AddError(summary, detail)
	return d
}
