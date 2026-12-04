package build

// resource_build_definition_framework_process_params.go — the `process_parameters` block of
// betterado_build_definition: the parameter schema (inputs, source definitions and data-source
// bindings) a definition exposes when it is queued.
//
// Every attribute is Optional: the service echoes what it was sent and omits what it was not,
// except empty `aliases` and `properties`, which it reports as empty collections. Those fold back
// to null (see resource_build_definition_framework_collections.go), as do empty strings.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/distributedtaskcommon"
)

type buildDefinitionProcessParametersModel struct {
	Inputs             types.List `tfsdk:"inputs"`
	SourceDefinitions  types.List `tfsdk:"source_definitions"`
	DataSourceBindings types.List `tfsdk:"data_source_bindings"`
}

type buildDefinitionProcessInputModel struct {
	Name         types.String `tfsdk:"name"`
	Label        types.String `tfsdk:"label"`
	Type         types.String `tfsdk:"type"`
	DefaultValue types.String `tfsdk:"default_value"`
	GroupName    types.String `tfsdk:"group_name"`
	HelpMarkdown types.String `tfsdk:"help_markdown"`
	VisibleRule  types.String `tfsdk:"visible_rule"`
	Required     types.Bool   `tfsdk:"required"`
	Aliases      types.List   `tfsdk:"aliases"`
	Options      types.Map    `tfsdk:"options"`
	Properties   types.Map    `tfsdk:"properties"`
	Validation   types.List   `tfsdk:"validation"`
}

type buildDefinitionInputValidationModel struct {
	Expression types.String `tfsdk:"expression"`
	Message    types.String `tfsdk:"message"`
}

type buildDefinitionSourceDefinitionModel struct {
	AuthKey     types.String `tfsdk:"auth_key"`
	Endpoint    types.String `tfsdk:"endpoint"`
	KeySelector types.String `tfsdk:"key_selector"`
	Selector    types.String `tfsdk:"selector"`
	Target      types.String `tfsdk:"target"`
}

type buildDefinitionDataSourceBindingModel struct {
	DataSourceName           types.String `tfsdk:"data_source_name"`
	Target                   types.String `tfsdk:"target"`
	EndpointID               types.String `tfsdk:"endpoint_id"`
	EndpointURL              types.String `tfsdk:"endpoint_url"`
	RequestVerb              types.String `tfsdk:"request_verb"`
	RequestContent           types.String `tfsdk:"request_content"`
	ResultSelector           types.String `tfsdk:"result_selector"`
	ResultTemplate           types.String `tfsdk:"result_template"`
	InitialContextTemplate   types.String `tfsdk:"initial_context_template"`
	CallbackContextTemplate  types.String `tfsdk:"callback_context_template"`
	CallbackRequiredTemplate types.String `tfsdk:"callback_required_template"`
	Parameters               types.Map    `tfsdk:"parameters"`
	Headers                  types.List   `tfsdk:"headers"`
}

type buildDefinitionHeaderModel struct {
	Name  types.String `tfsdk:"name"`
	Value types.String `tfsdk:"value"`
}

var (
	bdFwStringListType = types.ListType{ElemType: types.StringType}
	bdFwStringMapType  = types.MapType{ElemType: types.StringType}

	bdFwInputValidationObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"expression": types.StringType,
		"message":    types.StringType,
	}}
	bdFwProcessInputObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":          types.StringType,
		"label":         types.StringType,
		"type":          types.StringType,
		"default_value": types.StringType,
		"group_name":    types.StringType,
		"help_markdown": types.StringType,
		"visible_rule":  types.StringType,
		"required":      types.BoolType,
		"aliases":       bdFwStringListType,
		"options":       bdFwStringMapType,
		"properties":    bdFwStringMapType,
		"validation":    types.ListType{ElemType: bdFwInputValidationObjType},
	}}
	bdFwSourceDefinitionObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"auth_key":     types.StringType,
		"endpoint":     types.StringType,
		"key_selector": types.StringType,
		"selector":     types.StringType,
		"target":       types.StringType,
	}}
	bdFwHeaderObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":  types.StringType,
		"value": types.StringType,
	}}
	bdFwDataSourceBindingObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"data_source_name":           types.StringType,
		"target":                     types.StringType,
		"endpoint_id":                types.StringType,
		"endpoint_url":               types.StringType,
		"request_verb":               types.StringType,
		"request_content":            types.StringType,
		"result_selector":            types.StringType,
		"result_template":            types.StringType,
		"initial_context_template":   types.StringType,
		"callback_context_template":  types.StringType,
		"callback_required_template": types.StringType,
		"parameters":                 bdFwStringMapType,
		"headers":                    types.ListType{ElemType: bdFwHeaderObjType},
	}}
	bdFwProcessParametersObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"inputs":               types.ListType{ElemType: bdFwProcessInputObjType},
		"source_definitions":   types.ListType{ElemType: bdFwSourceDefinitionObjType},
		"data_source_bindings": types.ListType{ElemType: bdFwDataSourceBindingObjType},
	}}
)

func bdFwOptionalString(description string) schema.StringAttribute {
	return schema.StringAttribute{Optional: true, Description: description}
}

func bdFwProcessParametersBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "The parameter schema of the definition: the inputs a run is queued with, and the sources and data-source " +
			"bindings that populate them.",
		Validators: []validator.List{listvalidator.SizeAtMost(1)},
		NestedObject: schema.NestedBlockObject{
			Blocks: map[string]schema.Block{
				"inputs": schema.ListNestedBlock{
					Description: "An input of the definition.",
					NestedObject: schema.NestedBlockObject{
						Attributes: map[string]schema.Attribute{
							"name":  schema.StringAttribute{Required: true, Description: "The name of the input.", Validators: []validator.String{bdFwStringNotWhitespace{}}},
							"label": bdFwOptionalString("The label shown for the input."),
							"type": schema.StringAttribute{
								Optional:      true,
								Computed:      true,
								Description:   "The input type, for example `string`, `boolean`, `pickList` or `radio`. The service defaults to `string`.",
								PlanModifiers: []planmodifier.String{bdFwKeepStateForUnknown()},
							},
							"default_value": bdFwOptionalString("The default value of the input."),
							"group_name":    bdFwOptionalString("The group the input is shown under."),
							"help_markdown": bdFwOptionalString("The help text of the input, as markdown."),
							"visible_rule":  bdFwOptionalString("The rule deciding when the input is visible, for example `other = value`."),
							"required":      schema.BoolAttribute{Optional: true, Description: "Whether the input is required."},
							"aliases":       schema.ListAttribute{Optional: true, ElementType: types.StringType, Description: "Alternative names of the input."},
							"options":       schema.MapAttribute{Optional: true, ElementType: types.StringType, Description: "The choices of a `pickList` or `radio` input: value to display text."},
							"properties":    schema.MapAttribute{Optional: true, ElementType: types.StringType, Description: "Further properties of the input."},
						},
						Blocks: map[string]schema.Block{
							"validation": schema.ListNestedBlock{
								Description: "The validation of the input.",
								Validators:  []validator.List{listvalidator.SizeAtMost(1)},
								NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{
									"expression": bdFwOptionalString("The conditional expression the value must satisfy."),
									"message":    bdFwOptionalString("The message explaining how to correct a failed validation."),
								}},
							},
						},
					},
				},
				"source_definitions": schema.ListNestedBlock{
					Description: "A source that populates an input from a service endpoint.",
					NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{
						"auth_key":     bdFwOptionalString("The authorization key."),
						"endpoint":     bdFwOptionalString("The endpoint to query."),
						"key_selector": bdFwOptionalString("The selector of the key in the result."),
						"selector":     bdFwOptionalString("The selector of the result."),
						"target":       bdFwOptionalString("The input the source populates."),
					}},
				},
				"data_source_bindings": schema.ListNestedBlock{
					Description: "A binding of a data source to an input.",
					NestedObject: schema.NestedBlockObject{
						Attributes: map[string]schema.Attribute{
							"data_source_name":           bdFwOptionalString("The name of the data source."),
							"target":                     bdFwOptionalString("The input the data source populates."),
							"endpoint_id":                bdFwOptionalString("The ID of the service endpoint."),
							"endpoint_url":               bdFwOptionalString("The URL of the service endpoint."),
							"request_verb":               bdFwOptionalString("The HTTP verb of the request."),
							"request_content":            bdFwOptionalString("The HTTP request body."),
							"result_selector":            bdFwOptionalString("The result selector."),
							"result_template":            bdFwOptionalString("The result template."),
							"initial_context_template":   bdFwOptionalString("The initial value of the query parameters."),
							"callback_context_template":  bdFwOptionalString("The pagination format of the data source."),
							"callback_required_template": bdFwOptionalString("Whether subsequent calls are needed."),
							"parameters":                 schema.MapAttribute{Optional: true, ElementType: types.StringType, Description: "The parameters of the data source."},
						},
						Blocks: map[string]schema.Block{
							"headers": schema.ListNestedBlock{
								Description: "An authorization header of the request.",
								NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{
									"name":  schema.StringAttribute{Required: true, Description: "The header name."},
									"value": schema.StringAttribute{Optional: true, Sensitive: true, Description: "The header value."},
								}},
							},
						},
					},
				},
			},
		},
	}
}

// ── expand ───────────────────────────────────────────────────────────────────

// expandBdFwProcessParameters converts the process_parameters block. No block yields nil.
func expandBdFwProcessParameters(ctx context.Context, list types.List) (*distributedtaskcommon.ProcessParameters, error) {
	if !bdFwKnown(list) || len(list.Elements()) == 0 {
		return nil, nil
	}
	var blocks []buildDefinitionProcessParametersModel
	if diags := list.ElementsAs(ctx, &blocks, false); diags.HasError() {
		return nil, fmt.Errorf("expanding process_parameters: %s", diags)
	}
	pp := &distributedtaskcommon.ProcessParameters{}
	var err error
	if pp.Inputs, err = expandBdFwProcessInputs(ctx, blocks[0].Inputs); err != nil {
		return nil, err
	}
	if pp.SourceDefinitions, err = expandBdFwSourceDefinitions(ctx, blocks[0].SourceDefinitions); err != nil {
		return nil, err
	}
	if pp.DataSourceBindings, err = expandBdFwDataSourceBindings(ctx, blocks[0].DataSourceBindings); err != nil {
		return nil, err
	}
	return pp, nil
}

func expandBdFwProcessInputs(ctx context.Context, list types.List) (*[]distributedtaskcommon.TaskInputDefinitionBase, error) {
	if !bdFwKnown(list) || len(list.Elements()) == 0 {
		return nil, nil
	}
	var models []buildDefinitionProcessInputModel
	if diags := list.ElementsAs(ctx, &models, false); diags.HasError() {
		return nil, fmt.Errorf("expanding process_parameters.inputs: %s", diags)
	}
	out := make([]distributedtaskcommon.TaskInputDefinitionBase, 0, len(models))
	for i, m := range models {
		in := distributedtaskcommon.TaskInputDefinitionBase{
			Name:         bdFwStringPtr(m.Name),
			Label:        bdFwNonEmptyStringPtr(m.Label),
			Type:         bdFwNonEmptyStringPtr(m.Type),
			DefaultValue: bdFwNonEmptyStringPtr(m.DefaultValue),
			GroupName:    bdFwNonEmptyStringPtr(m.GroupName),
			HelpMarkDown: bdFwNonEmptyStringPtr(m.HelpMarkdown),
			VisibleRule:  bdFwNonEmptyStringPtr(m.VisibleRule),
			Required:     bdFwBoolPtr(m.Required),
		}
		aliases, err := bdFwStringsFromList(ctx, m.Aliases)
		if err != nil {
			return nil, fmt.Errorf("process_parameters.inputs[%d].aliases: %w", i, err)
		}
		if aliases != nil {
			in.Aliases = &aliases
		}
		if options, oerr := bdFwStringsFromMap(ctx, m.Options); oerr != nil {
			return nil, fmt.Errorf("process_parameters.inputs[%d].options: %w", i, oerr)
		} else if options != nil {
			in.Options = &options
		}
		if props, perr := bdFwStringsFromMap(ctx, m.Properties); perr != nil {
			return nil, fmt.Errorf("process_parameters.inputs[%d].properties: %w", i, perr)
		} else if props != nil {
			in.Properties = &props
		}
		if bdFwKnown(m.Validation) && len(m.Validation.Elements()) > 0 {
			var vs []buildDefinitionInputValidationModel
			if diags := m.Validation.ElementsAs(ctx, &vs, false); diags.HasError() {
				return nil, fmt.Errorf("process_parameters.inputs[%d].validation: %s", i, diags)
			}
			in.Validation = &distributedtaskcommon.TaskInputValidation{
				Expression: bdFwNonEmptyStringPtr(vs[0].Expression),
				Message:    bdFwNonEmptyStringPtr(vs[0].Message),
			}
		}
		out = append(out, in)
	}
	return &out, nil
}

func expandBdFwSourceDefinitions(ctx context.Context, list types.List) (*[]distributedtaskcommon.TaskSourceDefinitionBase, error) {
	if !bdFwKnown(list) || len(list.Elements()) == 0 {
		return nil, nil
	}
	var models []buildDefinitionSourceDefinitionModel
	if diags := list.ElementsAs(ctx, &models, false); diags.HasError() {
		return nil, fmt.Errorf("expanding process_parameters.source_definitions: %s", diags)
	}
	out := make([]distributedtaskcommon.TaskSourceDefinitionBase, 0, len(models))
	for _, m := range models {
		out = append(out, distributedtaskcommon.TaskSourceDefinitionBase{
			AuthKey:     bdFwNonEmptyStringPtr(m.AuthKey),
			Endpoint:    bdFwNonEmptyStringPtr(m.Endpoint),
			KeySelector: bdFwNonEmptyStringPtr(m.KeySelector),
			Selector:    bdFwNonEmptyStringPtr(m.Selector),
			Target:      bdFwNonEmptyStringPtr(m.Target),
		})
	}
	return &out, nil
}

func expandBdFwDataSourceBindings(ctx context.Context, list types.List) (*[]distributedtaskcommon.DataSourceBindingBase, error) {
	if !bdFwKnown(list) || len(list.Elements()) == 0 {
		return nil, nil
	}
	var models []buildDefinitionDataSourceBindingModel
	if diags := list.ElementsAs(ctx, &models, false); diags.HasError() {
		return nil, fmt.Errorf("expanding process_parameters.data_source_bindings: %s", diags)
	}
	out := make([]distributedtaskcommon.DataSourceBindingBase, 0, len(models))
	for i, m := range models {
		b := distributedtaskcommon.DataSourceBindingBase{
			DataSourceName:           bdFwNonEmptyStringPtr(m.DataSourceName),
			Target:                   bdFwNonEmptyStringPtr(m.Target),
			EndpointId:               bdFwNonEmptyStringPtr(m.EndpointID),
			EndpointUrl:              bdFwNonEmptyStringPtr(m.EndpointURL),
			RequestVerb:              bdFwNonEmptyStringPtr(m.RequestVerb),
			RequestContent:           bdFwNonEmptyStringPtr(m.RequestContent),
			ResultSelector:           bdFwNonEmptyStringPtr(m.ResultSelector),
			ResultTemplate:           bdFwNonEmptyStringPtr(m.ResultTemplate),
			InitialContextTemplate:   bdFwNonEmptyStringPtr(m.InitialContextTemplate),
			CallbackContextTemplate:  bdFwNonEmptyStringPtr(m.CallbackContextTemplate),
			CallbackRequiredTemplate: bdFwNonEmptyStringPtr(m.CallbackRequiredTemplate),
		}
		if params, err := bdFwStringsFromMap(ctx, m.Parameters); err != nil {
			return nil, fmt.Errorf("process_parameters.data_source_bindings[%d].parameters: %w", i, err)
		} else if params != nil {
			b.Parameters = &params
		}
		if bdFwKnown(m.Headers) && len(m.Headers.Elements()) > 0 {
			var hs []buildDefinitionHeaderModel
			if diags := m.Headers.ElementsAs(ctx, &hs, false); diags.HasError() {
				return nil, fmt.Errorf("process_parameters.data_source_bindings[%d].headers: %s", i, diags)
			}
			headers := make([]distributedtaskcommon.AuthorizationHeader, 0, len(hs))
			for _, h := range hs {
				headers = append(headers, distributedtaskcommon.AuthorizationHeader{
					Name: bdFwStringPtr(h.Name), Value: bdFwStringPtr(h.Value),
				})
			}
			b.Headers = &headers
		}
		out = append(out, b)
	}
	return &out, nil
}

// ── flatten ──────────────────────────────────────────────────────────────────

// flattenBdFwProcessParameters maps the API parameter schema onto the process_parameters block.
// An absent or empty schema yields no block. Elements are matched to the prior value by position,
// which is how the service keeps them.
func flattenBdFwProcessParameters(ctx context.Context, api *distributedtaskcommon.ProcessParameters, prior types.List) (types.List, error) {
	emptyList := types.ListValueMust(bdFwProcessParametersObjType, []attr.Value{})
	if api == nil || (len(bdFwDerefSlice(api.Inputs)) == 0 && len(bdFwDerefSlice(api.SourceDefinitions)) == 0 &&
		len(bdFwDerefSlice(api.DataSourceBindings)) == 0) {
		return emptyList, nil
	}
	var priorBlock buildDefinitionProcessParametersModel
	if bdFwKnown(prior) {
		var existing []buildDefinitionProcessParametersModel
		if diags := prior.ElementsAs(ctx, &existing, false); !diags.HasError() && len(existing) > 0 {
			priorBlock = existing[0]
		}
	}
	inputs, err := flattenBdFwProcessInputs(ctx, bdFwDerefSlice(api.Inputs), priorBlock.Inputs)
	if err != nil {
		return emptyList, err
	}
	sources, err := flattenBdFwSourceDefinitions(ctx, bdFwDerefSlice(api.SourceDefinitions), priorBlock.SourceDefinitions)
	if err != nil {
		return emptyList, err
	}
	bindings, err := flattenBdFwDataSourceBindings(ctx, bdFwDerefSlice(api.DataSourceBindings), priorBlock.DataSourceBindings)
	if err != nil {
		return emptyList, err
	}
	return bdFwListFrom(ctx, bdFwProcessParametersObjType, []buildDefinitionProcessParametersModel{{
		Inputs: inputs, SourceDefinitions: sources, DataSourceBindings: bindings,
	}})
}

func bdFwDerefSlice[T any](s *[]T) []T {
	if s == nil {
		return nil
	}
	return *s
}

// bdFwOptionalBool maps an optional API bool: absent is null, and false folds to null when the
// prior value was null.
func bdFwOptionalBool(api *bool, prior types.Bool) types.Bool {
	if api == nil || (!*api && prior.IsNull()) {
		return types.BoolNull()
	}
	return types.BoolValue(*api)
}

// bdFwPriorAt returns prior[i] or the zero value; the zero value's collections are null.
func bdFwPriorAt[T any](ctx context.Context, list types.List, i int) T {
	var zero T
	if !bdFwKnown(list) {
		return zero
	}
	var all []T
	if diags := list.ElementsAs(ctx, &all, false); diags.HasError() || i >= len(all) {
		return zero
	}
	return all[i]
}

func flattenBdFwProcessInputs(ctx context.Context, api []distributedtaskcommon.TaskInputDefinitionBase, prior types.List) (types.List, error) {
	models := make([]buildDefinitionProcessInputModel, 0, len(api))
	for i, in := range api {
		p := bdFwPriorAt[buildDefinitionProcessInputModel](ctx, prior, i)
		m := buildDefinitionProcessInputModel{
			Name:  bdFwStringOrNull(in.Name),
			Label: bdFwStringFromAPI(in.Label, p.Label),
			// The service defaults an input's type to "string", so Type is Optional+Computed.
			Type:         bdFwStringOrNull(in.Type),
			DefaultValue: bdFwStringFromAPI(in.DefaultValue, p.DefaultValue),
			GroupName:    bdFwStringFromAPI(in.GroupName, p.GroupName),
			HelpMarkdown: bdFwStringFromAPI(in.HelpMarkDown, p.HelpMarkdown),
			VisibleRule:  bdFwStringFromAPI(in.VisibleRule, p.VisibleRule),
			Required:     bdFwOptionalBool(in.Required, p.Required),
			Aliases:      bdFwOptionalListFromAPI(in.Aliases, p.Aliases),
			Options:      bdFwOptionalMapFromAPI(in.Options, p.Options),
			Properties:   bdFwOptionalMapFromAPI(in.Properties, p.Properties),
			Validation:   types.ListValueMust(bdFwInputValidationObjType, []attr.Value{}),
		}
		if v := in.Validation; v != nil && (v.Expression != nil || v.Message != nil) {
			pv := bdFwPriorAt[buildDefinitionInputValidationModel](ctx, p.Validation, 0)
			list, err := bdFwListFrom(ctx, bdFwInputValidationObjType, []buildDefinitionInputValidationModel{{
				Expression: bdFwStringFromAPI(v.Expression, pv.Expression),
				Message:    bdFwStringFromAPI(v.Message, pv.Message),
			}})
			if err != nil {
				return types.ListNull(bdFwProcessInputObjType), fmt.Errorf("process_parameters.inputs[%d].validation: %w", i, err)
			}
			m.Validation = list
		}
		models = append(models, m)
	}
	return bdFwListFrom(ctx, bdFwProcessInputObjType, models)
}

func flattenBdFwSourceDefinitions(ctx context.Context, api []distributedtaskcommon.TaskSourceDefinitionBase, prior types.List) (types.List, error) {
	models := make([]buildDefinitionSourceDefinitionModel, 0, len(api))
	for i, s := range api {
		p := bdFwPriorAt[buildDefinitionSourceDefinitionModel](ctx, prior, i)
		// The service reports the fields a source leaves out as empty strings.
		models = append(models, buildDefinitionSourceDefinitionModel{
			AuthKey:     bdFwStringFromAPI(s.AuthKey, p.AuthKey),
			Endpoint:    bdFwStringFromAPI(s.Endpoint, p.Endpoint),
			KeySelector: bdFwStringFromAPI(s.KeySelector, p.KeySelector),
			Selector:    bdFwStringFromAPI(s.Selector, p.Selector),
			Target:      bdFwStringFromAPI(s.Target, p.Target),
		})
	}
	return bdFwListFrom(ctx, bdFwSourceDefinitionObjType, models)
}

func flattenBdFwDataSourceBindings(ctx context.Context, api []distributedtaskcommon.DataSourceBindingBase, prior types.List) (types.List, error) {
	models := make([]buildDefinitionDataSourceBindingModel, 0, len(api))
	for i, b := range api {
		p := bdFwPriorAt[buildDefinitionDataSourceBindingModel](ctx, prior, i)
		headers := types.ListValueMust(bdFwHeaderObjType, []attr.Value{})
		if hs := bdFwDerefSlice(b.Headers); len(hs) > 0 {
			ph := []buildDefinitionHeaderModel{}
			if bdFwKnown(p.Headers) {
				_ = p.Headers.ElementsAs(ctx, &ph, false).HasError()
			}
			hm := make([]buildDefinitionHeaderModel, 0, len(hs))
			for j, h := range hs {
				value := bdFwStringOrNull(h.Value)
				// The service may withhold a header value: keep the configured one.
				if value.IsNull() && j < len(ph) {
					value = ph[j].Value
				}
				hm = append(hm, buildDefinitionHeaderModel{Name: bdFwStringOrNull(h.Name), Value: value})
			}
			list, err := bdFwListFrom(ctx, bdFwHeaderObjType, hm)
			if err != nil {
				return types.ListNull(bdFwDataSourceBindingObjType), fmt.Errorf("process_parameters.data_source_bindings[%d].headers: %w", i, err)
			}
			headers = list
		}
		models = append(models, buildDefinitionDataSourceBindingModel{
			DataSourceName:           bdFwStringFromAPI(b.DataSourceName, p.DataSourceName),
			Target:                   bdFwStringFromAPI(b.Target, p.Target),
			EndpointID:               bdFwStringFromAPI(b.EndpointId, p.EndpointID),
			EndpointURL:              bdFwStringFromAPI(b.EndpointUrl, p.EndpointURL),
			RequestVerb:              bdFwStringFromAPI(b.RequestVerb, p.RequestVerb),
			RequestContent:           bdFwStringFromAPI(b.RequestContent, p.RequestContent),
			ResultSelector:           bdFwStringFromAPI(b.ResultSelector, p.ResultSelector),
			ResultTemplate:           bdFwStringFromAPI(b.ResultTemplate, p.ResultTemplate),
			InitialContextTemplate:   bdFwStringFromAPI(b.InitialContextTemplate, p.InitialContextTemplate),
			CallbackContextTemplate:  bdFwStringFromAPI(b.CallbackContextTemplate, p.CallbackContextTemplate),
			CallbackRequiredTemplate: bdFwStringFromAPI(b.CallbackRequiredTemplate, p.CallbackRequiredTemplate),
			Parameters:               bdFwOptionalMapFromAPI(b.Parameters, p.Parameters),
			Headers:                  headers,
		})
	}
	return bdFwListFrom(ctx, bdFwDataSourceBindingObjType, models)
}
