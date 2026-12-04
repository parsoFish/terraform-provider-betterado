package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// publishersInputDescriptorModel is one input descriptor of a publisher or of one of its
// event types: the name, mode and validation of an input a subscription can set.
type publishersInputDescriptorModel struct {
	ID                         types.String `tfsdk:"id"`
	Name                       types.String `tfsdk:"name"`
	Description                types.String `tfsdk:"description"`
	Type                       types.String `tfsdk:"type"`
	InputMode                  types.String `tfsdk:"input_mode"`
	GroupName                  types.String `tfsdk:"group_name"`
	ValueHint                  types.String `tfsdk:"value_hint"`
	IsConfidential             types.Bool   `tfsdk:"is_confidential"`
	UseInDefaultDescription    types.Bool   `tfsdk:"use_in_default_description"`
	HasDynamicValueInformation types.Bool   `tfsdk:"has_dynamic_value_information"`
	DependencyInputIDs         types.List   `tfsdk:"dependency_input_ids"`
	DataType                   types.String `tfsdk:"data_type"`
	IsRequired                 types.Bool   `tfsdk:"is_required"`
	MinLength                  types.Int64  `tfsdk:"min_length"`
	MaxLength                  types.Int64  `tfsdk:"max_length"`
	MinValue                   types.String `tfsdk:"min_value"`
	MaxValue                   types.String `tfsdk:"max_value"`
	Pattern                    types.String `tfsdk:"pattern"`
	DefaultValue               types.String `tfsdk:"default_value"`
	IsLimitedToPossibleValues  types.Bool   `tfsdk:"is_limited_to_possible_values"`
	PossibleValues             types.List   `tfsdk:"possible_values"`
}

// publishersEventTypeModel is one event type a publisher supports.
type publishersEventTypeModel struct {
	ID                        types.String                     `tfsdk:"id"`
	Name                      types.String                     `tfsdk:"name"`
	Description               types.String                     `tfsdk:"description"`
	SupportedResourceVersions types.List                       `tfsdk:"supported_resource_versions"`
	InputDescriptors          []publishersInputDescriptorModel `tfsdk:"input_descriptors"`
}

// publishersItemModel is one publisher.
type publishersItemModel struct {
	ID                  types.String                     `tfsdk:"id"`
	Name                types.String                     `tfsdk:"name"`
	Description         types.String                     `tfsdk:"description"`
	ServiceInstanceType types.String                     `tfsdk:"service_instance_type"`
	InputDescriptors    []publishersInputDescriptorModel `tfsdk:"input_descriptors"`
	SupportedEvents     []publishersEventTypeModel       `tfsdk:"supported_events"`
}

// publishersDataModel is the tfsdk model of betterado_servicehook_publishers.
type publishersDataModel struct {
	ID              types.String          `tfsdk:"id"`
	PublisherIDs    types.Set             `tfsdk:"publisher_ids"`
	PublisherInputs types.Map             `tfsdk:"publisher_inputs"`
	Publishers      []publishersItemModel `tfsdk:"publishers"`
}

func publishersInputDescriptorAttributes() map[string]schema.Attribute {
	str := func(d string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: d} }
	flag := func(d string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: d} }
	return map[string]schema.Attribute{
		"id":                            str("The identifier of the input, the key to use in a subscription's inputs."),
		"name":                          str("The localized name of the input."),
		"description":                   str("What the input is used for."),
		"type":                          str("The underlying data type of the input value, when the service states one."),
		"input_mode":                    str("How the value is entered, for example `textBox`, `combo`, `checkBox` or `none`."),
		"group_name":                    str("The localized name of the group the input belongs to."),
		"value_hint":                    str("A hint for the input value."),
		"is_confidential":               flag("Whether the input is confidential, such as a password."),
		"use_in_default_description":    flag("Whether the input is part of the generated default description of an action."),
		"has_dynamic_value_information": flag("Whether the possible values are dynamic and depend on the inputs in `dependency_input_ids`."),
		"dependency_input_ids": schema.ListAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "The ids of the inputs this input's value depends on.",
		},
		"data_type":                     str("The data type the value is validated as, for example `string`, `guid`, `boolean`, `number` or `uri`."),
		"is_required":                   flag("Whether the input is required."),
		"min_length":                    schema.Int64Attribute{Computed: true, Description: "The minimum length of the value."},
		"max_length":                    schema.Int64Attribute{Computed: true, Description: "The maximum length of the value."},
		"min_value":                     str("The minimum numeric value."),
		"max_value":                     str("The maximum numeric value."),
		"pattern":                       str("The regular expression the value must match."),
		"default_value":                 str("The default value of the input."),
		"is_limited_to_possible_values": flag("Whether the value must be one of `possible_values`."),
		"possible_values": schema.ListAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "The values the input can take, when the service lists them.",
		},
	}
}

func publishersAttributes() map[string]schema.Attribute {
	str := func(d string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: d} }
	return map[string]schema.Attribute{
		"id":                    str("The identifier of the publisher, for example `tfs`."),
		"name":                  str("The localized name of the publisher."),
		"description":           str("The localized description of the publisher."),
		"service_instance_type": str("The service instance type of a first-party publisher."),
		"input_descriptors": schema.ListNestedAttribute{
			Computed:     true,
			Description:  "The inputs of the publisher, such as `projectId`.",
			NestedObject: schema.NestedAttributeObject{Attributes: publishersInputDescriptorAttributes()},
		},
		"supported_events": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The event types the publisher supports.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"id":          str("The identifier of the event type, for example `git.push`."),
				"name":        str("The localized name of the event type."),
				"description": str("The localized description of the event type."),
				"supported_resource_versions": schema.ListAttribute{
					Computed: true, ElementType: types.StringType,
					Description: "The versions of the event's resource payload.",
				},
				"input_descriptors": schema.ListNestedAttribute{
					Computed:     true,
					Description:  "The inputs of the event type, such as `branch`.",
					NestedObject: schema.NestedAttributeObject{Attributes: publishersInputDescriptorAttributes()},
				},
			}},
		},
	}
}
