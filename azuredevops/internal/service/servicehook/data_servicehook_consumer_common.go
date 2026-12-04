package servicehook

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// This file holds what the four consumer data sources share: the nested
// schema of a consumer action and of an input descriptor, the models those
// schemas bind to, and the functions that flatten the SDK objects into them.

// configureConsumerClient reads the provider data every consumer data source gets.
func configureConsumerClient(providerData any, diags *diag.Diagnostics) *client.AggregatedClient {
	if providerData == nil {
		return nil
	}
	c, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", providerData))
		return nil
	}
	return c
}

// inputValidationModel is the validation rule of one input descriptor.
type inputValidationModel struct {
	DataType                    types.String `tfsdk:"data_type"`
	IsRequired                  types.Bool   `tfsdk:"is_required"`
	MinLength                   types.Int64  `tfsdk:"min_length"`
	MaxLength                   types.Int64  `tfsdk:"max_length"`
	MinValue                    types.String `tfsdk:"min_value"`
	MaxValue                    types.String `tfsdk:"max_value"`
	Pattern                     types.String `tfsdk:"pattern"`
	PatternMismatchErrorMessage types.String `tfsdk:"pattern_mismatch_error_message"`
}

// possibleValueModel is one value an input may take.
type possibleValueModel struct {
	Value        types.String `tfsdk:"value"`
	DisplayValue types.String `tfsdk:"display_value"`
}

// inputValuesModel is the set of values an input may take.
type inputValuesModel struct {
	DefaultValue              types.String         `tfsdk:"default_value"`
	IsLimitedToPossibleValues types.Bool           `tfsdk:"is_limited_to_possible_values"`
	PossibleValues            []possibleValueModel `tfsdk:"possible_values"`
}

// inputDescriptorModel is one input a consumer or a consumer action takes.
type inputDescriptorModel struct {
	ID                         types.String          `tfsdk:"id"`
	Name                       types.String          `tfsdk:"name"`
	Description                types.String          `tfsdk:"description"`
	Type                       types.String          `tfsdk:"type"`
	InputMode                  types.String          `tfsdk:"input_mode"`
	GroupName                  types.String          `tfsdk:"group_name"`
	ValueHint                  types.String          `tfsdk:"value_hint"`
	IsConfidential             types.Bool            `tfsdk:"is_confidential"`
	UseInDefaultDescription    types.Bool            `tfsdk:"use_in_default_description"`
	HasDynamicValueInformation types.Bool            `tfsdk:"has_dynamic_value_information"`
	DependencyInputIDs         types.List            `tfsdk:"dependency_input_ids"`
	Validation                 *inputValidationModel `tfsdk:"validation"`
	Values                     *inputValuesModel     `tfsdk:"values"`
}

// consumerActionModel is one action of a consumer, as it appears in a list.
type consumerActionModel struct {
	ID                           types.String           `tfsdk:"id"`
	ConsumerID                   types.String           `tfsdk:"consumer_id"`
	Name                         types.String           `tfsdk:"name"`
	Description                  types.String           `tfsdk:"description"`
	SupportedEventTypes          types.List             `tfsdk:"supported_event_types"`
	SupportedResourceVersions    types.Map              `tfsdk:"supported_resource_versions"`
	AllowResourceVersionOverride types.Bool             `tfsdk:"allow_resource_version_override"`
	InputDescriptors             []inputDescriptorModel `tfsdk:"input_descriptors"`
}

// externalConfigurationModel is how a consumer's subscriptions are configured
// when that happens on the consumer's own site.
type externalConfigurationModel struct {
	CreateSubscriptionURL        types.String `tfsdk:"create_subscription_url"`
	EditSubscriptionPropertyName types.String `tfsdk:"edit_subscription_property_name"`
	HostedOnly                   types.Bool   `tfsdk:"hosted_only"`
}

// consumerModel is one consumer, as it appears in a list.
type consumerModel struct {
	ID                    types.String                `tfsdk:"id"`
	Name                  types.String                `tfsdk:"name"`
	Description           types.String                `tfsdk:"description"`
	AuthenticationType    types.String                `tfsdk:"authentication_type"`
	ImageURL              types.String                `tfsdk:"image_url"`
	InformationURL        types.String                `tfsdk:"information_url"`
	ExternalConfiguration *externalConfigurationModel `tfsdk:"external_configuration"`
	InputDescriptors      []inputDescriptorModel      `tfsdk:"input_descriptors"`
	Actions               []consumerActionModel       `tfsdk:"actions"`
}

func consumerComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func consumerComputedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, Description: description}
}

func consumerComputedInt(description string) schema.Int64Attribute {
	return schema.Int64Attribute{Computed: true, Description: description}
}

// inputDescriptorsAttribute is the schema of a list of input descriptors.
func inputDescriptorsAttribute(description string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: description,
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":                         consumerComputedString("The key of the input, as it is named in `consumer_inputs` or `sensitive_consumer_inputs` of a subscription."),
			"name":                       consumerComputedString("The label of the input."),
			"description":                consumerComputedString("What the input is used for."),
			"type":                       consumerComputedString("The underlying data type of the input, when the service names one."),
			"input_mode":                 consumerComputedString("How the value is entered: `none`, `textBox`, `passwordBox`, `combo`, `radioButtons`, `checkBox` or `textArea`."),
			"group_name":                 consumerComputedString("The group the input belongs to, when it has one."),
			"value_hint":                 consumerComputedString("A hint for the value, which a UI shows as a placeholder."),
			"is_confidential":            consumerComputedBool("Whether the input is a secret, such as a password or key. Set such inputs in `sensitive_consumer_inputs`."),
			"use_in_default_description": consumerComputedBool("Whether the input is part of the service's generated description of the action."),
			"has_dynamic_value_information": consumerComputedBool("Whether the allowed values depend on the values of the inputs in " +
				"`dependency_input_ids` and are looked up from the consumer's own service."),
			"dependency_input_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The inputs whose values the allowed values of this input depend on.",
			},
			"validation": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The rule a value of the input must satisfy. Null when the service names none.",
				Attributes: map[string]schema.Attribute{
					"data_type":                      consumerComputedString("The data type of the value: `none`, `string`, `number`, `boolean`, `guid` or `uri`."),
					"is_required":                    consumerComputedBool("Whether the input must be set."),
					"min_length":                     consumerComputedInt("The minimum length of the value."),
					"max_length":                     consumerComputedInt("The maximum length of the value."),
					"min_value":                      consumerComputedString("The minimum value of a number."),
					"max_value":                      consumerComputedString("The maximum value of a number."),
					"pattern":                        consumerComputedString("The regular expression the value must match."),
					"pattern_mismatch_error_message": consumerComputedString("The message the service gives when the value does not match `pattern`."),
				},
			},
			"values": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The values the input may take. Null when the service names none.",
				Attributes: map[string]schema.Attribute{
					"default_value":                 consumerComputedString("The value the service uses when the input is not set."),
					"is_limited_to_possible_values": consumerComputedBool("Whether the value must be one of `possible_values`, or those are only suggestions."),
					"possible_values": schema.ListNestedAttribute{
						Computed:    true,
						Description: "The values the input may take.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"value":         consumerComputedString("The value to set."),
							"display_value": consumerComputedString("The label the service shows for the value."),
						}},
					},
				},
			},
		}},
	}
}

// consumerActionAttributes are the attributes of an action that a list and the
// single action data source have in common.
func consumerActionAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name":        consumerComputedString("The name of the action."),
		"description": consumerComputedString("What the action does."),
		"supported_event_types": schema.ListAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The event types the action accepts. `*` stands for every event type.",
		},
		"supported_resource_versions": schema.MapAttribute{
			Computed:    true,
			ElementType: types.ListType{ElemType: types.StringType},
			Description: "The resource versions the action accepts, by event type.",
		},
		"allow_resource_version_override": consumerComputedBool("Whether a subscription may choose the resource version of the event payload."),
		"input_descriptors":               inputDescriptorsAttribute("The inputs of the action, set in `consumer_inputs` and `sensitive_consumer_inputs` of a subscription."),
	}
}

// consumerActionsAttribute is the schema of a list of actions.
func consumerActionsAttribute(description string) schema.ListNestedAttribute {
	attrs := consumerActionAttributes()
	attrs["id"] = consumerComputedString("The action id, as it is set in `consumer_action_id` of a subscription.")
	attrs["consumer_id"] = consumerComputedString("The consumer the action belongs to.")
	return schema.ListNestedAttribute{
		Computed:     true,
		Description:  description,
		NestedObject: schema.NestedAttributeObject{Attributes: attrs},
	}
}

// consumerAttributes are the attributes of a consumer that a list and the
// single consumer data source have in common.
func consumerAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name":                consumerComputedString("The name of the consumer."),
		"description":         consumerComputedString("What the consumer is."),
		"authentication_type": consumerComputedString("How the consumer authenticates: `none` or `external`. `external` consumers take their credentials as consumer inputs."),
		"image_url":           consumerComputedString("The URL of the consumer's logo."),
		"information_url":     consumerComputedString("The URL of the consumer's documentation."),
		"external_configuration": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "Set only when subscriptions for the consumer are configured on the consumer's own site.",
			Attributes: map[string]schema.Attribute{
				"create_subscription_url":         consumerComputedString("The site where a subscription is created."),
				"edit_subscription_property_name": consumerComputedString("The name of the input that holds the URL where a subscription is edited."),
				"hosted_only":                     consumerComputedBool("Whether the external configuration applies only to Azure DevOps Services."),
			},
		},
		"input_descriptors": inputDescriptorsAttribute("The inputs of the consumer itself (its credentials and endpoint), set in `consumer_inputs` and `sensitive_consumer_inputs` of a subscription."),
		"actions":           consumerActionsAttribute("The actions of the consumer."),
	}
}

func consumerStringValue(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func consumerBoolValue(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func consumerIntValue(i *int) types.Int64 {
	if i == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*i))
}

func consumerBoundValue(f *float64) types.String {
	if f == nil {
		return types.StringNull()
	}
	return types.StringValue(strconv.FormatFloat(*f, 'f', -1, 64))
}

// consumerStringList builds a list; a missing list is empty, not null, so a
// configuration can index it without a null check.
func consumerStringList(ctx context.Context, items *[]string) (types.List, diag.Diagnostics) {
	values := []string{}
	if items != nil {
		values = *items
	}
	return types.ListValueFrom(ctx, types.StringType, values)
}

func flattenInputDescriptors(ctx context.Context, in *[]forminput.InputDescriptor) ([]inputDescriptorModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := []inputDescriptorModel{}
	if in == nil {
		return out, diags
	}
	for _, d := range *in {
		deps, listDiags := consumerStringList(ctx, d.DependencyInputIds)
		diags.Append(listDiags...)

		m := inputDescriptorModel{
			ID:                         consumerStringValue(d.Id),
			Name:                       consumerStringValue(d.Name),
			Description:                consumerStringValue(d.Description),
			Type:                       consumerStringValue(d.Type),
			GroupName:                  consumerStringValue(d.GroupName),
			ValueHint:                  consumerStringValue(d.ValueHint),
			IsConfidential:             consumerBoolValue(d.IsConfidential),
			UseInDefaultDescription:    consumerBoolValue(d.UseInDefaultDescription),
			HasDynamicValueInformation: consumerBoolValue(d.HasDynamicValueInformation),
			DependencyInputIDs:         deps,
			InputMode:                  types.StringNull(),
		}
		if d.InputMode != nil {
			m.InputMode = types.StringValue(string(*d.InputMode))
		}
		if v := d.Validation; v != nil {
			validation := &inputValidationModel{
				IsRequired:                  consumerBoolValue(v.IsRequired),
				MinLength:                   consumerIntValue(v.MinLength),
				MaxLength:                   consumerIntValue(v.MaxLength),
				MinValue:                    consumerBoundValue(v.MinValue),
				MaxValue:                    consumerBoundValue(v.MaxValue),
				Pattern:                     consumerStringValue(v.Pattern),
				PatternMismatchErrorMessage: consumerStringValue(v.PatternMismatchErrorMessage),
				DataType:                    types.StringNull(),
			}
			if v.DataType != nil {
				validation.DataType = types.StringValue(string(*v.DataType))
			}
			m.Validation = validation
		}
		if v := d.Values; v != nil {
			values := &inputValuesModel{
				DefaultValue:              consumerStringValue(v.DefaultValue),
				IsLimitedToPossibleValues: consumerBoolValue(v.IsLimitedToPossibleValues),
				PossibleValues:            []possibleValueModel{},
			}
			if v.PossibleValues != nil {
				for _, pv := range *v.PossibleValues {
					values.PossibleValues = append(values.PossibleValues, possibleValueModel{
						Value:        consumerStringValue(pv.Value),
						DisplayValue: consumerStringValue(pv.DisplayValue),
					})
				}
			}
			m.Values = values
		}
		out = append(out, m)
	}
	return out, diags
}

func flattenConsumerAction(ctx context.Context, in servicehooks.ConsumerAction) (consumerActionModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	eventTypes, d := consumerStringList(ctx, in.SupportedEventTypes)
	diags.Append(d...)

	versions := map[string][]string{}
	if in.SupportedResourceVersions != nil {
		versions = *in.SupportedResourceVersions
	}
	supportedVersions, d := types.MapValueFrom(ctx, types.ListType{ElemType: types.StringType}, versions)
	diags.Append(d...)

	descriptors, d := flattenInputDescriptors(ctx, in.InputDescriptors)
	diags.Append(d...)

	return consumerActionModel{
		ID:                           consumerStringValue(in.Id),
		ConsumerID:                   consumerStringValue(in.ConsumerId),
		Name:                         consumerStringValue(in.Name),
		Description:                  consumerStringValue(in.Description),
		SupportedEventTypes:          eventTypes,
		SupportedResourceVersions:    supportedVersions,
		AllowResourceVersionOverride: consumerBoolValue(in.AllowResourceVersionOverride),
		InputDescriptors:             descriptors,
	}, diags
}

func flattenConsumerActions(ctx context.Context, in *[]servicehooks.ConsumerAction) ([]consumerActionModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := []consumerActionModel{}
	if in == nil {
		return out, diags
	}
	for _, a := range *in {
		m, d := flattenConsumerAction(ctx, a)
		diags.Append(d...)
		out = append(out, m)
	}
	return out, diags
}

func flattenConsumer(ctx context.Context, in servicehooks.Consumer) (consumerModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	descriptors, d := flattenInputDescriptors(ctx, in.InputDescriptors)
	diags.Append(d...)
	actions, d := flattenConsumerActions(ctx, in.Actions)
	diags.Append(d...)

	m := consumerModel{
		ID:                 consumerStringValue(in.Id),
		Name:               consumerStringValue(in.Name),
		Description:        consumerStringValue(in.Description),
		AuthenticationType: types.StringNull(),
		ImageURL:           consumerStringValue(in.ImageUrl),
		InformationURL:     consumerStringValue(in.InformationUrl),
		InputDescriptors:   descriptors,
		Actions:            actions,
	}
	if in.AuthenticationType != nil {
		m.AuthenticationType = types.StringValue(string(*in.AuthenticationType))
	}
	if e := in.ExternalConfiguration; e != nil {
		m.ExternalConfiguration = &externalConfigurationModel{
			CreateSubscriptionURL:        consumerStringValue(e.CreateSubscriptionUrl),
			EditSubscriptionPropertyName: consumerStringValue(e.EditSubscriptionPropertyName),
			HostedOnly:                   consumerBoolValue(e.HostedOnly),
		}
	}
	return m, diags
}
