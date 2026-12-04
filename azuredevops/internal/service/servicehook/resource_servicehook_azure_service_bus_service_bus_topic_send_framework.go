package servicehook

import (
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
)

const (
	serviceBusConsumerID        = "azureServiceBus"
	serviceBusTopicSendActionID = "serviceBusTopicSend"

	serviceBusTopicNameMaxLength        = 50
	serviceBusConnectionStringMaxLength = 500
)

// serviceBusNamePattern is the pattern the service holds a topic name to:
// letters, digits, periods, hyphens, underscores and slashes, starting and
// ending with a letter or digit.
var serviceBusNamePattern = regexp.MustCompile(`^[A-Za-z0-9]$|^[A-Za-z0-9][\w\-\./]*[A-Za-z0-9]$`)

// Values of the three payload options, as the service lists them. Unset is "All".
var (
	serviceBusResourceDetailsValues = []string{"minimal", "none"}
	serviceBusMessageValues         = []string{"text", "html", "markdown", "none"}
)

// serviceBusTopicSendModel is the state of
// betterado_servicehook_azure_service_bus_service_bus_topic_send.
type serviceBusTopicSendModel struct {
	typedSubscriptionFields
	ConnectionString       types.String `tfsdk:"connection_string"`
	TopicName              types.String `tfsdk:"topic_name"`
	BypassSerializer       types.Bool   `tfsdk:"bypass_serializer"`
	ResourceDetailsToSend  types.String `tfsdk:"resource_details_to_send"`
	MessagesToSend         types.String `tfsdk:"messages_to_send"`
	DetailedMessagesToSend types.String `tfsdk:"detailed_messages_to_send"`
	ResourceVersion        types.String `tfsdk:"resource_version"`
}

func (m *serviceBusTopicSendModel) fields() *typedSubscriptionFields {
	return &m.typedSubscriptionFields
}

func (m *serviceBusTopicSendModel) consumerInputs() map[string]string {
	inputs := map[string]string{
		"connectionString": m.ConnectionString.ValueString(),
		"topicName":        m.TopicName.ValueString(),
	}
	if !m.BypassSerializer.IsNull() && !m.BypassSerializer.IsUnknown() {
		inputs["bypassSerializer"] = strconv.FormatBool(m.BypassSerializer.ValueBool())
	}
	for key, v := range map[string]types.String{
		"resourceDetailsToSend":  m.ResourceDetailsToSend,
		"messagesToSend":         m.MessagesToSend,
		"detailedMessagesToSend": m.DetailedMessagesToSend,
	} {
		if known(v) {
			inputs[key] = v.ValueString()
		}
	}
	return inputs
}

func (m *serviceBusTopicSendModel) resourceVersion() string {
	if known(m.ResourceVersion) {
		return m.ResourceVersion.ValueString()
	}
	return ""
}

// applyService takes what the service returned. The connection string comes
// back masked, so it stays what the configuration says. A payload option the
// service returns empty or not at all is "All", which is how it is unset.
func (m *serviceBusTopicSendModel) applyService(returned map[string]string, sub *servicehooks.Subscription) {
	m.ResourceVersion = stringOrNull(sub.ResourceVersion, m.ResourceVersion)
	if returned == nil {
		return
	}
	if v, ok := returned["topicName"]; ok {
		m.TopicName = types.StringValue(v)
	}
	m.ResourceDetailsToSend = typedOptionalString(returned, "resourceDetailsToSend")
	m.MessagesToSend = typedOptionalString(returned, "messagesToSend")
	m.DetailedMessagesToSend = typedOptionalString(returned, "detailedMessagesToSend")

	m.BypassSerializer = readFlag(returned["bypassSerializer"], m.BypassSerializer)
}

// readFlag reads a checkbox input. A flag that is off is false, so an unset flag
// and an explicit false can read back alike: the prior null stays null and the
// prior false stays false. A flag that was true and is no longer is read as it is.
func readFlag(returned string, prior types.Bool) types.Bool {
	v, err := strconv.ParseBool(returned)
	switch {
	case err == nil && v:
		return types.BoolValue(true)
	case err == nil:
		if prior.IsNull() || prior.IsUnknown() {
			return types.BoolNull()
		}
		return types.BoolValue(false)
	case prior.IsNull() || prior.IsUnknown() || prior.ValueBool():
		return types.BoolNull()
	default:
		return prior
	}
}

// NewServicehookAzureServiceBusServiceBusTopicSendResource returns the
// framework resource for betterado_servicehook_azure_service_bus_service_bus_topic_send.
func NewServicehookAzureServiceBusServiceBusTopicSendResource() resource.Resource {
	return &typedSubscriptionResource{def: typedSubscriptionDef{
		typeSuffix: "servicehook_azure_service_bus_service_bus_topic_send",
		consumerID: serviceBusConsumerID,
		actionID:   serviceBusTopicSendActionID,
		description: "Manages a service hooks subscription that sends a message to an Azure Service Bus topic when an Azure DevOps event happens " +
			"(consumer `azureServiceBus`, action `serviceBusTopicSend`). The action accepts every event type of every publisher. " +
			"The connection string is sensitive and is never returned by the service: it is kept from the configuration, " +
			"drift in it is not detected, and it is null after an import.",
		attributes: serviceBusTopicSendAttributes,
		newModel:   func() typedSubscriptionModel { return &serviceBusTopicSendModel{} },
	}}
}

func serviceBusTopicSendAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"connection_string": schema.StringAttribute{
			Required:    true,
			Sensitive:   true,
			Description: "The SAS (shared access signature) connection string to connect to Azure Service Bus, as the Azure portal shows it.",
			Validators:  []validator.String{stringvalidator.LengthBetween(1, serviceBusConnectionStringMaxLength)},
		},
		"topic_name": schema.StringAttribute{
			Required: true,
			Description: "The name of the topic to send the message to. Letters, numbers, periods, hyphens, forward slashes and underscores; " +
				"it starts and ends with a letter or number. At most 50 characters. A topic that does not exist is created if the connection string has the permission to.",
			Validators: []validator.String{
				stringvalidator.LengthBetween(1, serviceBusTopicNameMaxLength),
				stringvalidator.RegexMatches(serviceBusNamePattern, "topic_name may contain only letters, numbers, periods, hyphens, forward slashes and underscores, and must start and end with a letter or number"),
			},
		},
		"bypass_serializer": schema.BoolAttribute{
			Optional: true,
			Description: "Send messages as non-serialized strings instead of as .NET serialized strings. Set it when the receiver is a non-.NET client. " +
				"Unset, the service sends serialized strings.",
		},
		"resource_details_to_send": schema.StringAttribute{
			Optional:    true,
			Description: "The resource fields to send: `minimal` or `none`. Unset sends all of them.",
			Validators:  []validator.String{stringvalidator.OneOf(serviceBusResourceDetailsValues...)},
		},
		"messages_to_send": schema.StringAttribute{
			Optional:    true,
			Description: "The messages to send: `text`, `html`, `markdown` or `none`. Unset sends all of them.",
			Validators:  []validator.String{stringvalidator.OneOf(serviceBusMessageValues...)},
		},
		"detailed_messages_to_send": schema.StringAttribute{
			Optional:    true,
			Description: "The detailed messages to send: `text`, `html`, `markdown` or `none`. Unset sends all of them.",
			Validators:  []validator.String{stringvalidator.OneOf(serviceBusMessageValues...)},
		},
		"resource_version": schema.StringAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "The version of the event payload resource the topic receives. The service picks the event type's version when unset.",
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
	}
}
