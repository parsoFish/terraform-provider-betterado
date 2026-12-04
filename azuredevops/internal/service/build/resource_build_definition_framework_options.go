package build

// resource_build_definition_framework_options.go — the `option` block (classic build options such
// as work-item linking) and the `properties` bag of betterado_build_definition, plus the expand
// step that applies the optional blocks to the API definition.

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

type buildDefinitionOptionModel struct {
	DefinitionID types.String `tfsdk:"definition_id"`
	Enabled      types.Bool   `tfsdk:"enabled"`
	Inputs       types.Map    `tfsdk:"inputs"`
}

var bdFwOptionObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"definition_id": types.StringType,
	"enabled":       types.BoolType,
	"inputs":        types.MapType{ElemType: types.StringType},
}}

// bdFwOptionBlock describes the classic build options of the definition.
func bdFwOptionBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "A classic build option applied to the definition, for example `Automatically link new work in this build` " +
			"(`5d58cc01-7c75-450c-be18-a388ddb129ec`) or `Create work item on failure` (`a9db38f9-9fdc-478c-b0f9-464221e58316`). " +
			"The options an organisation offers are listed by `GET {project}/_apis/build/options`.",
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"definition_id": schema.StringAttribute{
					Required:    true,
					Description: "The ID of the build option, as listed by the service.",
					Validators: []validator.String{
						stringvalidator.RegexMatches(bdFwUUIDRegexp, "must be a GUID"),
					},
				},
				"enabled": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether the option is enabled. Defaults to `true`.",
					Default:     bdFwStaticBool(true),
				},
				"inputs": schema.MapAttribute{
					Optional:    true,
					Computed:    true,
					ElementType: types.StringType,
					Description: "The option's inputs, keyed by input name. The service fills in the inputs you leave out; " +
						"once you set any, only the keys you set are tracked.",
					PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
				},
			},
		},
	}
}

// expandBdFwOptionalBlocks applies the option, properties, retention_rule and process_parameters
// settings to def. Unset values are left out of the request.
func expandBdFwOptionalBlocks(ctx context.Context, model buildDefinitionModel, def *build.BuildDefinition) error {
	options, err := expandBdFwOptions(ctx, model.Option)
	if err != nil {
		return err
	}
	def.Options = options

	rules, err := expandBdFwRetentionRules(ctx, model.RetentionRule)
	if err != nil {
		return err
	}
	def.RetentionRules = rules

	params, err := expandBdFwProcessParameters(ctx, model.ProcessParameters)
	if err != nil {
		return err
	}
	def.ProcessParameters = params

	props, err := bdFwStringsFromMap(ctx, model.Properties)
	if err != nil {
		return fmt.Errorf("expanding properties: %w", err)
	}
	if props != nil {
		def.Properties = props
	}
	return nil
}

// expandBdFwOptions converts the option blocks to API build options. An empty list is sent as an
// empty list, so removing the blocks removes the options.
func expandBdFwOptions(ctx context.Context, list types.List) (*[]build.BuildOption, error) {
	if !bdFwKnown(list) {
		return nil, nil
	}
	var models []buildDefinitionOptionModel
	if diags := list.ElementsAs(ctx, &models, false); diags.HasError() {
		return nil, fmt.Errorf("expanding option: %s", diags)
	}
	out := make([]build.BuildOption, 0, len(models))
	for i, m := range models {
		id, err := uuid.Parse(m.DefinitionID.ValueString())
		if err != nil {
			return nil, fmt.Errorf("option[%d].definition_id %q is not a GUID: %w", i, m.DefinitionID.ValueString(), err)
		}
		opt := build.BuildOption{
			Definition: &build.BuildOptionDefinitionReference{Id: &id},
			Enabled:    bdFwBoolPtr(m.Enabled),
		}
		inputs, err := bdFwStringsFromMap(ctx, m.Inputs)
		if err != nil {
			return nil, fmt.Errorf("option[%d].inputs: %w", i, err)
		}
		if inputs != nil {
			opt.Inputs = &inputs
		}
		out = append(out, opt)
	}
	return &out, nil
}

// flattenBdFwOptions maps the API options onto the option blocks. Inputs are matched to the prior
// blocks by option ID.
func flattenBdFwOptions(ctx context.Context, api *[]build.BuildOption, prior types.List) (types.List, error) {
	priorByID := map[string]buildDefinitionOptionModel{}
	if bdFwKnown(prior) {
		var existing []buildDefinitionOptionModel
		if diags := prior.ElementsAs(ctx, &existing, false); !diags.HasError() {
			for _, e := range existing {
				priorByID[e.DefinitionID.ValueString()] = e
			}
		}
	}
	var models []buildDefinitionOptionModel
	if api != nil {
		for _, o := range *api {
			if o.Definition == nil || o.Definition.Id == nil {
				return types.ListNull(bdFwOptionObjType), fmt.Errorf("the service returned a build option without an id")
			}
			id := o.Definition.Id.String()
			var api map[string]string
			if o.Inputs != nil {
				api = *o.Inputs
			}
			models = append(models, buildDefinitionOptionModel{
				DefinitionID: types.StringValue(id),
				Enabled:      types.BoolValue(o.Enabled != nil && *o.Enabled),
				Inputs:       bdFwMapFromAPI(api, priorByID[id].Inputs),
			})
		}
	}
	return bdFwListFrom(ctx, bdFwOptionObjType, models)
}

// bdFwDefinitionProperties reads BuildDefinition.Properties. The service returns each property as
// {"$type": "System.String", "$value": "..."}; a plain value is accepted too. A property whose
// value is not a string is reported in its default text form.
func bdFwDefinitionProperties(raw interface{}) map[string]string {
	if typed, ok := raw.(map[string]string); ok {
		return typed
	}
	props, ok := raw.(map[string]interface{})
	if !ok {
		return nil
	}
	out := make(map[string]string, len(props))
	for key, v := range props {
		if wrapped, ok := v.(map[string]interface{}); ok {
			v = wrapped["$value"]
		}
		if s, ok := v.(string); ok {
			out[key] = s
		} else if v != nil {
			out[key] = fmt.Sprint(v)
		}
	}
	return out
}
