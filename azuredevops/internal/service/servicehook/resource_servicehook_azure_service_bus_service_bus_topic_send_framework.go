package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookAzureServiceBusServiceBusTopicSendResource returns
// betterado_servicehook_azure_service_bus_service_bus_topic_send: a
// subscription whose consumer is Azure Service Bus and whose action sends a
// message to a topic. The action accepts every event type of every publisher.
func NewServicehookAzureServiceBusServiceBusTopicSendResource() resource.Resource {
	resourceDetails := []validator.String{stringvalidator.OneOf("minimal", "none")}
	messages := []validator.String{stringvalidator.OneOf("text", "html", "markdown", "none")}
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "azure_service_bus_service_bus_topic_send",
		ConsumerID:  "azureServiceBus",
		ActionID:    "serviceBusTopicSend",
		Description: "Manages a service hooks subscription that sends a message to an Azure Service Bus topic.",
		Inputs: []consumerActionInput{
			consumerActionServiceBusConnectionStringInput(),
			{
				Attr:        "topic_name",
				Key:         "topicName",
				Description: "The name of the topic to send the message to. The service creates the topic when it does not exist and the connection string has the permission.",
				Required:    true,
				Validators:  consumerActionServiceBusNameValidators(),
			},
			{
				Attr:        "bypass_serializer",
				Key:         "bypassSerializer",
				Description: "Send messages as non-serialized strings instead of .NET serialized strings. Set it when the receiver is not a .NET client.",
				Bool:        true,
			},
			{
				Attr:        "resource_details_to_send",
				Key:         "resourceDetailsToSend",
				Description: "The resource fields to send: `minimal` or `none`. Unset sends all.",
				Validators:  resourceDetails,
			},
			{
				Attr:        "messages_to_send",
				Key:         "messagesToSend",
				Description: "The messages to send: `text`, `html`, `markdown` or `none`. Unset sends all.",
				Validators:  messages,
			},
			{
				Attr:        "detailed_messages_to_send",
				Key:         "detailedMessagesToSend",
				Description: "The detailed messages to send: `text`, `html`, `markdown` or `none`. Unset sends all.",
				Validators:  messages,
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
