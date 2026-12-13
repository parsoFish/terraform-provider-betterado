package build

// resource_build_definition_framework_computed.go — the service-reported, read-only attributes of
// betterado_build_definition that describe how the definition resolved: quality, queue_id,
// process_type, process_resources and latest_completed_build.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

const (
	// yamlProcessType is the API's process type of a YAML pipeline.
	yamlProcessType = 2
)

var (
	// bdFwStringRefObjType is a reference by string id (service connections, secure files).
	bdFwStringRefObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":    types.StringType,
		"alias": types.StringType,
	}}
	// bdFwIntRefObjType is a reference by integer id (agent queues, variable groups).
	bdFwIntRefObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":    types.Int64Type,
		"alias": types.StringType,
	}}
	bdFwProcessResourcesObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"endpoints":       types.ListType{ElemType: bdFwStringRefObjType},
		"files":           types.ListType{ElemType: bdFwStringRefObjType},
		"queues":          types.ListType{ElemType: bdFwIntRefObjType},
		"variable_groups": types.ListType{ElemType: bdFwIntRefObjType},
	}}
)

// bdFwComputedAttributes are the read-only attributes this file owns.
func bdFwComputedAttributes() map[string]schema.Attribute {
	stringRef := schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"id":    schema.StringAttribute{Computed: true, Description: "The ID of the referenced resource."},
		"alias": schema.StringAttribute{Computed: true, Description: "The alias the pipeline uses for the resource."},
	}}
	intRef := schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"id":    schema.Int64Attribute{Computed: true, Description: "The ID of the referenced resource."},
		"alias": schema.StringAttribute{Computed: true, Description: "The alias the pipeline uses for the resource."},
	}}
	return map[string]schema.Attribute{
		"quality": schema.StringAttribute{
			Computed:      true,
			Description:   "The quality of the definition: `definition` for a normal definition or `draft` for a draft.",
			PlanModifiers: []planmodifier.String{bdFwUseStateForUnknown()},
		},
		"queue_id": schema.Int64Attribute{
			Computed:    true,
			Description: "The ID of the agent queue the definition resolved to (not the agent pool ID, see `agent_pool_id`).",
		},
		"latest_completed_build": schema.SingleNestedAttribute{
			Computed: true,
			Description: "The most recent completed build of the definition, null until a build of the definition has " +
				"completed. Refreshed on every read; it is not a setting.",
			Attributes:    bdFwLatestBuildAttributes(),
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		},
		"process_resources": schema.SingleNestedAttribute{
			Computed: true,
			Description: "The resources the service found the YAML pipeline referencing. All lists are empty when the " +
				"service reports none, and for classic pipelines.",
			Attributes: map[string]schema.Attribute{
				"endpoints":       schema.ListNestedAttribute{Computed: true, Description: "Service connections the pipeline references.", NestedObject: stringRef},
				"files":           schema.ListNestedAttribute{Computed: true, Description: "Secure files the pipeline references.", NestedObject: stringRef},
				"queues":          schema.ListNestedAttribute{Computed: true, Description: "Agent queues the pipeline references.", NestedObject: intRef},
				"variable_groups": schema.ListNestedAttribute{Computed: true, Description: "Variable groups the pipeline references.", NestedObject: intRef},
			},
		},
	}
}

// flattenBdFwComputed maps the read-only attributes onto the model. latest_completed_build is
// not set here: the service returns it only on a read with includeLatestBuilds.
func flattenBdFwComputed(def *build.BuildDefinition, model *buildDefinitionModel) error {
	model.Quality = types.StringNull()
	if def.Quality != nil {
		model.Quality = types.StringValue(string(*def.Quality))
	}
	model.QueueID = types.Int64Null()
	if def.Queue != nil && def.Queue.Id != nil {
		model.QueueID = types.Int64Value(int64(*def.Queue.Id))
	}
	resources, err := flattenBdFwProcessResources(def.Process)
	if err != nil {
		return err
	}
	model.ProcessResources = resources
	return nil
}

// bdFwProcessType reads process.type. The SDK decodes Process as interface{}, so the live
// response arrives as a map; the typed *build.YamlProcess is accepted too.
func bdFwProcessType(process interface{}) (int64, bool) {
	switch p := process.(type) {
	case map[string]interface{}:
		return bdFwJSONInt(p["type"])
	case *build.YamlProcess:
		if p != nil && p.Type != nil {
			return int64(*p.Type), true
		}
	case build.YamlProcess:
		if p.Type != nil {
			return int64(*p.Type), true
		}
	}
	return 0, false
}

// flattenBdFwProcessType maps process.type; a response that carries none keeps the prior value
// unless it is unknown, in which case the type follows from the shape (jobs make it a designer).
func flattenBdFwProcessType(process interface{}, hasJobs bool, prior types.Int64) types.Int64 {
	if n, ok := bdFwProcessType(process); ok {
		return types.Int64Value(n)
	}
	if bdFwKnown(prior) {
		return prior
	}
	if hasJobs {
		return types.Int64Value(designerProcessType)
	}
	return types.Int64Value(yamlProcessType)
}

// flattenBdFwProcessResources maps process.resources. A process without resources yields an
// object of empty lists, so the attribute is never null or unknown after a read.
func flattenBdFwProcessResources(process interface{}) (types.Object, error) {
	var res build.BuildProcessResources
	if m, ok := process.(map[string]interface{}); ok {
		if raw, present := m["resources"]; present && raw != nil {
			encoded, err := json.Marshal(raw)
			if err != nil {
				return types.ObjectNull(bdFwProcessResourcesObjType.AttrTypes), fmt.Errorf("encoding process.resources: %w", err)
			}
			if err := json.Unmarshal(encoded, &res); err != nil {
				return types.ObjectNull(bdFwProcessResourcesObjType.AttrTypes), fmt.Errorf("parsing process.resources: %w", err)
			}
		}
	} else if yp, ok := process.(*build.YamlProcess); ok && yp != nil && yp.Resources != nil {
		res = *yp.Resources
	}

	endpoints := []attr.Value{}
	if res.Endpoints != nil {
		for _, e := range *res.Endpoints {
			id := types.StringNull()
			if e.Id != nil {
				id = types.StringValue(e.Id.String())
			}
			endpoints = append(endpoints, bdFwRefObject(bdFwStringRefObjType, id, e.Alias))
		}
	}
	files := []attr.Value{}
	if res.Files != nil {
		for _, f := range *res.Files {
			id := types.StringNull()
			if f.Id != nil {
				id = types.StringValue(f.Id.String())
			}
			files = append(files, bdFwRefObject(bdFwStringRefObjType, id, f.Alias))
		}
	}
	queues := []attr.Value{}
	if res.Queues != nil {
		for _, q := range *res.Queues {
			queues = append(queues, bdFwRefObject(bdFwIntRefObjType, bdFwInt64FromAPI(q.Id), q.Alias))
		}
	}
	groups := []attr.Value{}
	if res.VariableGroups != nil {
		for _, g := range *res.VariableGroups {
			groups = append(groups, bdFwRefObject(bdFwIntRefObjType, bdFwInt64FromAPI(g.Id), g.Alias))
		}
	}
	obj, diags := types.ObjectValue(bdFwProcessResourcesObjType.AttrTypes, map[string]attr.Value{
		"endpoints":       types.ListValueMust(bdFwStringRefObjType, endpoints),
		"files":           types.ListValueMust(bdFwStringRefObjType, files),
		"queues":          types.ListValueMust(bdFwIntRefObjType, queues),
		"variable_groups": types.ListValueMust(bdFwIntRefObjType, groups),
	})
	if diags.HasError() {
		return types.ObjectNull(bdFwProcessResourcesObjType.AttrTypes), fmt.Errorf("converting process_resources: %s", diags)
	}
	return obj, nil
}

func bdFwRefObject(objType types.ObjectType, id attr.Value, alias *string) attr.Value {
	return types.ObjectValueMust(objType.AttrTypes, map[string]attr.Value{
		"id":    id,
		"alias": bdFwStringOrNull(alias),
	})
}

// validateProcessShape checks the settings that only make sense for one kind of process against
// the jobs the configuration declares: process_type must agree with jobs, and retention_rule
// needs a classic pipeline.
func (r *BuildDefinitionResource) validateProcessShape(ctx context.Context, req resource.ValidateConfigRequest, jobs types.List) diag.Diagnostics {
	var diags diag.Diagnostics
	var processType types.Int64
	var rules types.List
	diags.Append(req.Config.GetAttribute(ctx, path.Root("process_type"), &processType)...)
	diags.Append(req.Config.GetAttribute(ctx, path.Root("retention_rule"), &rules)...)
	if diags.HasError() {
		return diags
	}
	diags.Append(bdFwValidateProcessType(processType, jobs)...)
	diags.Append(bdFwValidateRetention(rules, jobs)...)
	return diags
}

// bdFwValidateProcessType rejects a process_type that contradicts the jobs block.
func bdFwValidateProcessType(processType types.Int64, jobs types.List) diag.Diagnostics {
	var diags diag.Diagnostics
	if !bdFwKnown(processType) || jobs.IsUnknown() {
		return diags
	}
	hasJobs := bdFwKnown(jobs) && len(jobs.Elements()) > 0
	switch {
	case processType.ValueInt64() == designerProcessType && !hasJobs:
		diags.AddAttributeError(path.Root("process_type"), "Conflicting build definition process",
			"process_type 1 is a classic designer pipeline, which needs at least one jobs block.")
	case processType.ValueInt64() == yamlProcessType && hasJobs:
		diags.AddAttributeError(path.Root("process_type"), "Conflicting build definition process",
			"process_type 2 is a YAML pipeline, which has no jobs: remove the jobs blocks or set process_type to 1.")
	}
	return diags
}
