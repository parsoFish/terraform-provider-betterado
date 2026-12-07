package release

// resource_release_definition_process_ext_framework.go — the process parameters of the stages of
// betterado_release_definition: the full definition of an input (label, help, grouping, options,
// validation, visibility) and the source definitions. The data source bindings live in
// resource_release_definition_stage_ext_framework.go.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionSourceDefinitionModel maps one distributedtaskcommon.TaskSourceDefinitionBase.
type releaseDefinitionSourceDefinitionModel struct {
	AuthKey     types.String `tfsdk:"auth_key"`
	Endpoint    types.String `tfsdk:"endpoint"`
	KeySelector types.String `tfsdk:"key_selector"`
	Selector    types.String `tfsdk:"selector"`
	Target      types.String `tfsdk:"target"`
}

var releaseDefinitionSourceDefinitionAttrTypes = map[string]attr.Type{
	"auth_key":     types.StringType,
	"endpoint":     types.StringType,
	"key_selector": types.StringType,
	"selector":     types.StringType,
	"target":       types.StringType,
}

// releaseDefinitionProcessInputExtraModel holds the attributes of a process parameter input beyond its name, default
// value and type.
type releaseDefinitionProcessInputExtraModel struct {
	Aliases              types.List   `tfsdk:"aliases"`
	GroupName            types.String `tfsdk:"group_name"`
	HelpMarkdown         types.String `tfsdk:"help_markdown"`
	Label                types.String `tfsdk:"label"`
	Options              types.Map    `tfsdk:"options"`
	Properties           types.Map    `tfsdk:"properties"`
	Required             types.Bool   `tfsdk:"required"`
	ValidationExpression types.String `tfsdk:"validation_expression"`
	ValidationMessage    types.String `tfsdk:"validation_message"`
	VisibleRule          types.String `tfsdk:"visible_rule"`
}

// releaseDefinitionProcessInputExtraAttrTypes are the attribute types of releaseDefinitionProcessInputExtraModel.
var releaseDefinitionProcessInputExtraAttrTypes = map[string]attr.Type{
	"aliases":               types.ListType{ElemType: types.StringType},
	"group_name":            types.StringType,
	"help_markdown":         types.StringType,
	"label":                 types.StringType,
	"options":               types.MapType{ElemType: types.StringType},
	"properties":            types.MapType{ElemType: types.StringType},
	"required":              types.BoolType,
	"validation_expression": types.StringType,
	"validation_message":    types.StringType,
	"visible_rule":          types.StringType,
}

// releaseDefinitionProcessInputAttrTypes are the attribute types of an input: its name, default value and type, and the
// rest.
func releaseDefinitionProcessInputAttrTypes() map[string]attr.Type {
	attrTypes := map[string]attr.Type{
		"name":           types.StringType,
		"default_value":  types.StringType,
		"parameter_type": types.StringType,
	}
	for name, t := range releaseDefinitionProcessInputExtraAttrTypes {
		attrTypes[name] = t
	}
	return attrTypes
}

// releaseDefinitionProcessInputExtraOf is the part of an input model beyond its name, default value and type.
func releaseDefinitionProcessInputExtraOf(m processParameterInputModel) releaseDefinitionProcessInputExtraModel {
	return releaseDefinitionProcessInputExtraModel{
		Aliases:              m.Aliases,
		GroupName:            m.GroupName,
		HelpMarkdown:         m.HelpMarkdown,
		Label:                m.Label,
		Options:              m.Options,
		Properties:           m.Properties,
		Required:             m.Required,
		ValidationExpression: m.ValidationExpression,
		ValidationMessage:    m.ValidationMessage,
		VisibleRule:          m.VisibleRule,
	}
}

// releaseDefinitionProcessInputExtraAttributes are the schema attributes of a process parameter input beyond its name,
// default value and type. The service omits what it holds empty, so a string or a collection is null when unset.
func releaseDefinitionProcessInputExtraAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"aliases": schema.ListAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			Validators:          []validator.List{listvalidator.SizeAtLeast(1)},
			MarkdownDescription: "Alternative names of the input.",
		},
		"group_name":    releaseDefinitionBindingString("Name of the group the input is shown in."),
		"help_markdown": releaseDefinitionBindingString("Help text of the input, as markdown."),
		"label":         releaseDefinitionBindingString("Label of the input."),
		"options": schema.MapAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			Validators:          []validator.Map{mapvalidator.SizeAtLeast(1)},
			MarkdownDescription: "Options of a pick list input, keyed by value, with the text shown for it.",
		},
		"properties": schema.MapAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			Validators:          []validator.Map{mapvalidator.SizeAtLeast(1)},
			MarkdownDescription: "Properties of the input, keyed by name.",
		},
		"required": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Whether the input must be given a value. False when not set.",
		},
		"validation_expression": releaseDefinitionBindingString("Conditional expression that checks the value of the input."),
		"validation_message":    releaseDefinitionBindingString("Message that tells how to correct a value that fails the validation expression."),
		"visible_rule":          releaseDefinitionBindingString("Rule that decides whether the input is visible, as an expression over other inputs."),
	}
}

// releaseDefinitionSourceDefinitionAttribute is stages[].process_parameters[].source_definition.
func releaseDefinitionSourceDefinitionAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
		MarkdownDescription: "Source definitions of the process parameters: how the service reads the options of an input from an endpoint.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"auth_key":     releaseDefinitionBindingString("Key that selects the authorization of the request."),
				"endpoint":     releaseDefinitionBindingString("Endpoint the request is made to."),
				"key_selector": releaseDefinitionBindingString("Selector that picks the key of an option out of the response."),
				"selector":     releaseDefinitionBindingString("Selector that picks the options out of the response."),
				"target":       releaseDefinitionBindingString("Name of the input the definition fills."),
			},
		},
	}
}

// releaseDefinitionProcessParametersAttribute is stages[].process_parameters.
func releaseDefinitionProcessParametersAttribute() schema.Attribute {
	inputAttributes := map[string]schema.Attribute{
		"name": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString(""),
			MarkdownDescription: "Parameter name.",
		},
		"default_value": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString(""),
			MarkdownDescription: "Default value.",
		},
		"parameter_type": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString(""),
			MarkdownDescription: "Parameter type string.",
		},
	}
	for name, attribute := range releaseDefinitionProcessInputExtraAttributes() {
		inputAttributes[name] = attribute
	}
	return schema.ListNestedAttribute{
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
		MarkdownDescription: "Process parameters (max 1 block).",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"input": schema.ListNestedAttribute{
					Optional:            true,
					Computed:            true,
					PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
					MarkdownDescription: "Input parameter definitions.",
					NestedObject:        schema.NestedAttributeObject{Attributes: inputAttributes},
				},
				"data_source_binding": releaseDefinitionDataSourceBindingAttribute(),
				"source_definition":   releaseDefinitionSourceDefinitionAttribute(),
			},
		},
	}
}

// releaseDefinitionStringMapOf decodes a map of strings, nil when it is null, unknown or empty.
func releaseDefinitionStringMapOf(ctx context.Context, m types.Map, what string) (*map[string]string, error) {
	if m.IsNull() || m.IsUnknown() {
		return nil, nil
	}
	var values map[string]string
	if d := m.ElementsAs(ctx, &values, false); d.HasError() {
		return nil, fmt.Errorf("decoding %s: %s", what, d)
	}
	if len(values) == 0 {
		return nil, nil
	}
	return &values, nil
}

// releaseDefinitionStringMapValue is a map read from the service: null when it holds none.
func releaseDefinitionStringMapValue(m *map[string]string) (types.Map, diag.Diagnostics) {
	if m == nil || len(*m) == 0 {
		return types.MapNull(types.StringType), nil
	}
	values := make(map[string]attr.Value, len(*m))
	for k, v := range *m {
		values[k] = types.StringValue(v)
	}
	return types.MapValue(types.StringType, values)
}

// releaseDefinitionExpandProcessInput applies the attributes of an input beyond its name, default value and type to the
// API model.
func releaseDefinitionExpandProcessInput(ctx context.Context, extra releaseDefinitionProcessInputExtraModel, input *distributedtaskcommon.TaskInputDefinitionBase) error {
	if !extra.Aliases.IsNull() && !extra.Aliases.IsUnknown() {
		var aliases []string
		if d := extra.Aliases.ElementsAs(ctx, &aliases, false); d.HasError() {
			return fmt.Errorf("decoding aliases: %s", d)
		}
		if len(aliases) > 0 {
			input.Aliases = &aliases
		}
	}
	input.GroupName = releaseDefinitionOptionalString(extra.GroupName)
	input.HelpMarkDown = releaseDefinitionOptionalString(extra.HelpMarkdown)
	input.Label = releaseDefinitionOptionalString(extra.Label)
	input.VisibleRule = releaseDefinitionOptionalString(extra.VisibleRule)
	options, err := releaseDefinitionStringMapOf(ctx, extra.Options, "options")
	if err != nil {
		return err
	}
	input.Options = options
	properties, err := releaseDefinitionStringMapOf(ctx, extra.Properties, "properties")
	if err != nil {
		return err
	}
	input.Properties = properties
	if !extra.Required.IsNull() && !extra.Required.IsUnknown() {
		input.Required = converter.Bool(extra.Required.ValueBool())
	}
	expression := releaseDefinitionOptionalString(extra.ValidationExpression)
	message := releaseDefinitionOptionalString(extra.ValidationMessage)
	if expression != nil || message != nil {
		input.Validation = &distributedtaskcommon.TaskInputValidation{Expression: expression, Message: message}
	}
	return nil
}

// releaseDefinitionFlattenProcessInputExtra reads the attributes of an input beyond its name, default value and type.
func releaseDefinitionFlattenProcessInputExtra(input distributedtaskcommon.TaskInputDefinitionBase) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	aliases := types.ListNull(types.StringType)
	if input.Aliases != nil && len(*input.Aliases) > 0 {
		values := make([]attr.Value, 0, len(*input.Aliases))
		for _, alias := range *input.Aliases {
			values = append(values, types.StringValue(alias))
		}
		var d diag.Diagnostics
		aliases, d = types.ListValue(types.StringType, values)
		diags.Append(d...)
	}
	options, d := releaseDefinitionStringMapValue(input.Options)
	diags.Append(d...)
	properties, d := releaseDefinitionStringMapValue(input.Properties)
	diags.Append(d...)
	// The service omits a false, so an input it sends no flag for is not required.
	required := types.BoolValue(converter.ToBool(input.Required, false))
	expression, message := types.StringNull(), types.StringNull()
	if input.Validation != nil {
		expression = releaseDefinitionBindingStringValue(input.Validation.Expression)
		message = releaseDefinitionBindingStringValue(input.Validation.Message)
	}
	return map[string]attr.Value{
		"aliases":               aliases,
		"group_name":            releaseDefinitionBindingStringValue(input.GroupName),
		"help_markdown":         releaseDefinitionBindingStringValue(input.HelpMarkDown),
		"label":                 releaseDefinitionBindingStringValue(input.Label),
		"options":               options,
		"properties":            properties,
		"required":              required,
		"validation_expression": expression,
		"validation_message":    message,
		"visible_rule":          releaseDefinitionBindingStringValue(input.VisibleRule),
	}, diags
}

// releaseDefinitionExpandSourceDefinitions converts the source_definition list to the API model. It returns nil when
// the list is unset or empty.
func releaseDefinitionExpandSourceDefinitions(ctx context.Context, list types.List) (*[]distributedtaskcommon.TaskSourceDefinitionBase, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var models []releaseDefinitionSourceDefinitionModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding source_definition: %s", d)
	}
	if len(models) == 0 {
		return nil, nil
	}
	definitions := make([]distributedtaskcommon.TaskSourceDefinitionBase, 0, len(models))
	for _, m := range models {
		definitions = append(definitions, distributedtaskcommon.TaskSourceDefinitionBase{
			AuthKey:     releaseDefinitionOptionalString(m.AuthKey),
			Endpoint:    releaseDefinitionOptionalString(m.Endpoint),
			KeySelector: releaseDefinitionOptionalString(m.KeySelector),
			Selector:    releaseDefinitionOptionalString(m.Selector),
			Target:      releaseDefinitionOptionalString(m.Target),
		})
	}
	return &definitions, nil
}

// releaseDefinitionFlattenSourceDefinitions converts the source definitions of the service to the source_definition
// list; an empty list when it holds none.
func releaseDefinitionFlattenSourceDefinitions(definitions *[]distributedtaskcommon.TaskSourceDefinitionBase) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: releaseDefinitionSourceDefinitionAttrTypes}
	if definitions == nil || len(*definitions) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), diags
	}
	objs := make([]attr.Value, 0, len(*definitions))
	for _, def := range *definitions {
		obj, d := types.ObjectValue(releaseDefinitionSourceDefinitionAttrTypes, map[string]attr.Value{
			"auth_key":     releaseDefinitionBindingStringValue(def.AuthKey),
			"endpoint":     releaseDefinitionBindingStringValue(def.Endpoint),
			"key_selector": releaseDefinitionBindingStringValue(def.KeySelector),
			"selector":     releaseDefinitionBindingStringValue(def.Selector),
			"target":       releaseDefinitionBindingStringValue(def.Target),
		})
		diags.Append(d...)
		objs = append(objs, obj)
	}
	list, d := types.ListValue(elemType, objs)
	diags.Append(d...)
	return list, diags
}
