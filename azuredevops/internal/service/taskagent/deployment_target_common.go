package taskagent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

// deploymentTargetAgentAttrTypes is the object type of the "agent" attribute of
// betterado_deployment_target (resource and data source).
var deploymentTargetAgentAttrTypes = map[string]attr.Type{
	"id":             types.Int64Type,
	"name":           types.StringType,
	"status":         types.StringType,
	"version":        types.StringType,
	"enabled":        types.BoolType,
	"os_description": types.StringType,
}

// deploymentTargetValues is a deployment target flattened into framework values.
type deploymentTargetValues struct {
	TargetID   types.Int64
	Name       types.String
	Tags       types.Set
	Agent      types.Object
	Properties types.Map
}

// deploymentTargetFlattenMachine turns the API object into framework values. The agent
// registration is owned by the agent software, so everything but the tags is
// read-only.
func deploymentTargetFlattenMachine(machine *taskagent.DeploymentMachine) (deploymentTargetValues, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := deploymentTargetValues{
		TargetID:   types.Int64Null(),
		Name:       types.StringNull(),
		Tags:       types.SetValueMust(types.StringType, []attr.Value{}),
		Agent:      types.ObjectNull(deploymentTargetAgentAttrTypes),
		Properties: types.MapValueMust(types.StringType, map[string]attr.Value{}),
	}
	if machine == nil {
		diags.AddError("Empty deployment target", "the service returned no deployment target")
		return out, diags
	}
	if machine.Id != nil {
		out.TargetID = types.Int64Value(int64(*machine.Id))
	}

	if machine.Tags != nil {
		elems := make([]attr.Value, 0, len(*machine.Tags))
		for _, tag := range *machine.Tags {
			elems = append(elems, types.StringValue(tag))
		}
		tags, d := types.SetValue(types.StringType, elems)
		diags.Append(d...)
		out.Tags = tags
	}

	if agent := machine.Agent; agent != nil {
		if agent.Name != nil {
			out.Name = types.StringValue(*agent.Name)
		}
		obj, d := types.ObjectValue(deploymentTargetAgentAttrTypes, map[string]attr.Value{
			"id":             deploymentTargetOptInt(agent.Id),
			"name":           deploymentTargetOptString(agent.Name),
			"status":         deploymentTargetAgentStatus(agent.Status),
			"version":        deploymentTargetOptString(agent.Version),
			"enabled":        deploymentTargetOptBool(agent.Enabled),
			"os_description": deploymentTargetOptString(agent.OsDescription),
		})
		diags.Append(d...)
		out.Agent = obj
	}

	props, d := types.MapValue(types.StringType, flattenDeploymentTargetProperties(machine.Properties))
	diags.Append(d...)
	out.Properties = props
	return out, diags
}

func deploymentTargetOptInt(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func deploymentTargetOptString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func deploymentTargetOptBool(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

func deploymentTargetAgentStatus(v *taskagent.TaskAgentStatus) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*v))
}

// flattenDeploymentTargetProperties turns the property bag of a target into a
// string map. The service wraps every value as {"$type": ..., "$value": ...}
// beside a "$type" and "$count" entry for the bag itself; those markers are
// dropped. A value that is not a string is kept as its JSON text.
func flattenDeploymentTargetProperties(raw interface{}) map[string]attr.Value {
	out := map[string]attr.Value{}
	bag, ok := raw.(map[string]interface{})
	if !ok {
		return out
	}
	for key, value := range bag {
		if strings.HasPrefix(key, "$") {
			continue
		}
		if wrapped, isWrapped := value.(map[string]interface{}); isWrapped {
			if inner, hasValue := wrapped["$value"]; hasValue {
				value = inner
			}
		}
		out[key] = types.StringValue(deploymentTargetPropertyText(value))
	}
	return out
}

func deploymentTargetPropertyText(value interface{}) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(encoded)
	}
}

// deploymentTargetTagsFromSet reads the tags of a configured or planned set.
func deploymentTargetTagsFromSet(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	tags := []string{}
	if set.IsNull() || set.IsUnknown() {
		return tags, nil
	}
	diags := set.ElementsAs(ctx, &tags, false)
	sort.Strings(tags)
	return tags, diags
}

// deploymentTargetSameTags reports whether two tag lists hold the same tags.
func deploymentTargetSameTags(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	left := append([]string(nil), a...)
	right := append([]string(nil), b...)
	sort.Strings(left)
	sort.Strings(right)
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// deploymentTargetTagList returns the tags of an API target, nil as empty.
func deploymentTargetTagList(machine *taskagent.DeploymentMachine) []string {
	if machine == nil || machine.Tags == nil {
		return []string{}
	}
	return *machine.Tags
}
