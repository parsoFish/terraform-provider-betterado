package build

// datasource_build_definition_framework_process.go — the classic build options, the process
// parameter schema, the process resources and the process type of
// data.betterado_build_definition. The values come from the resource's own flatten run without a
// prior value, so the data source and the resource report them alike.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// bddsDsProcessAttributes are the attributes this file owns.
func bddsDsProcessAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"process_type": schema.Int64Attribute{
			Computed:    true,
			Description: "The type of the process: `1` for a classic designer pipeline, `2` for a YAML pipeline.",
		},
		"option":             bddsDsOptionAttribute(),
		"process_parameters": bddsDsProcessParametersAttribute(),
		"process_resources":  bddsDsProcessResourcesAttribute(),
	}
}

func bddsDsOptionAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The classic build options applied to the definition.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"definition_id": schema.StringAttribute{Computed: true, Description: "The ID of the build option."},
			"enabled":       schema.BoolAttribute{Computed: true, Description: "Whether the option is enabled."},
			"inputs":        schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The inputs of the option, keyed by input name."},
		}},
	}
}

func bddsDsProcessParametersAttribute() schema.Attribute {
	str := func(description string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The parameter schema of the definition: the inputs a run is queued with, and the sources and data-source bindings that populate them. Empty when the definition has none.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"inputs": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The inputs of the definition.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name":          str("The name of the input."),
					"label":         str("The label shown for the input."),
					"type":          str("The input type, for example `string`, `boolean`, `pickList` or `radio`."),
					"default_value": str("The default value of the input."),
					"group_name":    str("The group the input is shown under."),
					"help_markdown": str("The help text of the input, as markdown."),
					"visible_rule":  str("The rule deciding when the input is visible."),
					"required":      schema.BoolAttribute{Computed: true, Description: "Whether the input is required."},
					"aliases":       schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Alternative names of the input."},
					"options":       schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The choices of a `pickList` or `radio` input: value to display text."},
					"properties":    schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Further properties of the input."},
					"validation": schema.ListNestedAttribute{
						Computed:    true,
						Description: "The validation of the input.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"expression": str("The conditional expression the value must satisfy."),
							"message":    str("The message explaining how to correct a failed validation."),
						}},
					},
				}},
			},
			"source_definitions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The sources that populate an input from a service endpoint.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"auth_key":     str("The authorization key."),
					"endpoint":     str("The endpoint to query."),
					"key_selector": str("The selector of the key in the result."),
					"selector":     str("The selector of the result."),
					"target":       str("The input the source populates."),
				}},
			},
			"data_source_bindings": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The bindings of a data source to an input.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"data_source_name":           str("The name of the data source."),
					"target":                     str("The input the data source populates."),
					"endpoint_id":                str("The ID of the service endpoint."),
					"endpoint_url":               str("The URL of the service endpoint."),
					"request_verb":               str("The HTTP verb of the request."),
					"request_content":            str("The HTTP request body."),
					"result_selector":            str("The result selector."),
					"result_template":            str("The result template."),
					"initial_context_template":   str("The initial value of the query parameters."),
					"callback_context_template":  str("The pagination format of the data source."),
					"callback_required_template": str("Whether subsequent calls are needed."),
					"parameters":                 schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The parameters of the data source."},
					"headers": schema.ListNestedAttribute{
						Computed:    true,
						Description: "The authorization headers of the request.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"name":  str("The header name."),
							"value": schema.StringAttribute{Computed: true, Sensitive: true, Description: "The header value; null when the service withholds it."},
						}},
					},
				}},
			},
		}},
	}
}

func bddsDsProcessResourcesAttribute() schema.Attribute {
	stringRef := schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"id":    schema.StringAttribute{Computed: true, Description: "The ID of the referenced resource."},
		"alias": schema.StringAttribute{Computed: true, Description: "The alias the pipeline uses for the resource."},
	}}
	intRef := schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"id":    schema.Int64Attribute{Computed: true, Description: "The ID of the referenced resource."},
		"alias": schema.StringAttribute{Computed: true, Description: "The alias the pipeline uses for the resource."},
	}}
	return schema.SingleNestedAttribute{
		Computed: true,
		Description: "The resources the service found the YAML pipeline referencing. All lists are empty when the " +
			"service reports none, and for classic pipelines.",
		Attributes: map[string]schema.Attribute{
			"endpoints":       schema.ListNestedAttribute{Computed: true, Description: "Service connections the pipeline references.", NestedObject: stringRef},
			"files":           schema.ListNestedAttribute{Computed: true, Description: "Secure files the pipeline references.", NestedObject: stringRef},
			"queues":          schema.ListNestedAttribute{Computed: true, Description: "Agent queues the pipeline references.", NestedObject: intRef},
			"variable_groups": schema.ListNestedAttribute{Computed: true, Description: "Variable groups the pipeline references.", NestedObject: intRef},
		},
	}
}

// bddsDsFlattenProcess maps the options, the process parameters, the process resources and the
// process type onto the model. hasJobs says whether the definition has designer jobs, which
// decides the process type when the service reports none.
func bddsDsFlattenProcess(ctx context.Context, def *build.BuildDefinition, hasJobs bool, model *buildDefinitionDataSourceModel) error {
	var err error
	if model.Option, err = flattenBdFwOptions(ctx, def.Options, types.ListNull(bdFwOptionObjType)); err != nil {
		return fmt.Errorf("option: %w", err)
	}
	if model.ProcessParameters, err = flattenBdFwProcessParameters(ctx, def.ProcessParameters, types.ListNull(bdFwProcessParametersObjType)); err != nil {
		return fmt.Errorf("process_parameters: %w", err)
	}
	if model.ProcessResources, err = flattenBdFwProcessResources(def.Process); err != nil {
		return fmt.Errorf("process_resources: %w", err)
	}
	model.ProcessType = flattenBdFwProcessType(def.Process, hasJobs, types.Int64Null())
	return nil
}
