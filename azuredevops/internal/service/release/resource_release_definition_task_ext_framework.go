package release

// resource_release_definition_task_ext_framework.go — schema, expand and flatten helpers for the
// workflow task attributes that deploy phase tasks and gate tasks share (the task reference name,
// the environment variables and the override inputs), and for the gate task attributes that a deploy
// phase task already carries (continue on error, the injected check reference).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionTaskStringMapAttrTypes is the element type of the task string maps.
var releaseDefinitionTaskStringMapType = types.MapType{ElemType: types.StringType}

// releaseDefinitionTaskExtraAttributes returns the task attributes a deploy phase task and a gate
// task have in common; both nested attribute sets include them.
func releaseDefinitionTaskExtraAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"ref_name": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Reference name of the task, used to address its output variables in expressions. Unset when the task has none.",
		},
		"environment": schema.MapAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "Environment variables of the task as key/value pairs.",
		},
		"override_inputs": schema.MapAttribute{
			Optional:    true,
			Computed:    true,
			ElementType: types.StringType,
			MarkdownDescription: "Override inputs of the task as key/value pairs. The service accepts the key `TimeoutInMinutes` only " +
				"and rejects any other key when the definition is saved.",
		},
	}
}

// releaseDefinitionMergeAttributes returns base with the extra attributes added; an extra never replaces an existing attribute.
func releaseDefinitionMergeAttributes(base, extra map[string]schema.Attribute) map[string]schema.Attribute {
	merged := make(map[string]schema.Attribute, len(base)+len(extra))
	for name, a := range base {
		merged[name] = a
	}
	for name, a := range extra {
		if _, exists := merged[name]; !exists {
			merged[name] = a
		}
	}
	return merged
}

// releaseDefinitionGateTaskExtraAttributes returns the gate task attributes beyond the ones
// shared with deploy phase tasks.
func releaseDefinitionGateTaskExtraAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"continue_on_error": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(false),
			MarkdownDescription: "Whether the gate evaluation continues when this task fails.",
		},
		"check_config": releaseDefinitionCheckConfigAttribute(),
	}
}

// releaseDefinitionApplyTaskExtras sets the shared extra attributes on a typed workflow task.
func releaseDefinitionApplyTaskExtras(ctx context.Context, task *releaseapi.WorkflowTask, refName types.String, environment, overrideInputs types.Map) error {
	if !refName.IsNull() && !refName.IsUnknown() && refName.ValueString() != "" {
		task.RefName = converter.String(refName.ValueString())
	}
	env, err := releaseDefinitionTaskStringMap(ctx, environment, "environment")
	if err != nil {
		return err
	}
	task.Environment = env
	override, err := releaseDefinitionTaskStringMap(ctx, overrideInputs, "override_inputs")
	if err != nil {
		return err
	}
	task.OverrideInputs = override
	return nil
}

// releaseDefinitionTaskStringMap decodes a task string map; nil when it is null, unknown or empty.
func releaseDefinitionTaskStringMap(ctx context.Context, m types.Map, name string) (*map[string]string, error) {
	if m.IsNull() || m.IsUnknown() {
		return nil, nil
	}
	var out map[string]string
	if d := m.ElementsAs(ctx, &out, false); d.HasError() {
		return nil, fmt.Errorf("decoding task %s: %s", name, d)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return &out, nil
}

// releaseDefinitionTaskRefNameValue maps a reference name from the service; null when it is empty.
func releaseDefinitionTaskRefNameValue(refName *string) types.String {
	if refName == nil || *refName == "" {
		return types.StringNull()
	}
	return types.StringValue(*refName)
}

// releaseDefinitionTaskStringMapValue maps a typed task string map; an empty map when the service sent none.
func releaseDefinitionTaskStringMapValue(m *map[string]string) (types.Map, diag.Diagnostics) {
	elems := map[string]attr.Value{}
	if m != nil {
		for k, v := range *m {
			elems[k] = types.StringValue(v)
		}
	}
	return types.MapValue(types.StringType, elems)
}

// releaseDefinitionTaskRawStringMapValue maps a string map of a raw (decoded JSON) task; an empty map when absent.
func releaseDefinitionTaskRawStringMapValue(raw interface{}) (types.Map, diag.Diagnostics) {
	elems := map[string]attr.Value{}
	if m, ok := raw.(map[string]interface{}); ok {
		for k, v := range m {
			if s, ok := v.(string); ok {
				elems[k] = types.StringValue(s)
			}
		}
	}
	return types.MapValue(types.StringType, elems)
}

// releaseDefinitionGateTaskCheckConfig maps the check reference of a typed gate task; null when it has none.
func releaseDefinitionGateTaskCheckConfig(cfg *releaseapi.WorkflowTaskCheckConfig) (types.Object, diag.Diagnostics) {
	if cfg == nil {
		return types.ObjectNull(releaseDefinitionCheckConfigAttrTypes), nil
	}
	str := func(v *string) types.String {
		if v == nil {
			return types.StringNull()
		}
		return types.StringValue(*v)
	}
	return types.ObjectValue(releaseDefinitionCheckConfigAttrTypes, map[string]attr.Value{
		"id":            str(cfg.Id),
		"resource_name": str(cfg.ResourceName),
		"resource_type": str(cfg.ResourceType),
		"version":       str(cfg.Version),
	})
}
