package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookAzureServiceBusServiceBusNotificationHubSendResource returns
// betterado_servicehook_azure_service_bus_service_bus_notification_hub_send: a
// subscription whose consumer is Azure Service Bus and whose action sends a
// notification to a notification hub.
func NewServicehookAzureServiceBusServiceBusNotificationHubSendResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "azure_service_bus_service_bus_notification_hub_send",
		ConsumerID:  "azureServiceBus",
		ActionID:    "serviceBusNotificationHubSend",
		Description: "Manages a service hooks subscription that sends a notification to an Azure Service Bus notification hub.",
		Inputs: []consumerActionInput{
			consumerActionServiceBusConnectionStringInput(),
			{
				Attr:        "notification_hub_name",
				Key:         "notificationHubName",
				Description: "The name of the notification hub to send the notification to. The hub must already exist.",
				Required:    true,
				Validators:  consumerActionServiceBusNameValidators(),
			},
			{
				Attr:        "tags_expression",
				Key:         "tagsExpression",
				Description: "A tag expression: a boolean expression of tags with `&&`, `||`, `!` and round parentheses, for example `(A || B) && !C`. An expression of only ORs has at most 20 tags, any other at most 6; a tag is up to 120 characters of letters, numbers and `_@#.:-`.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(consumerActionServiceBusTagsMaxLength),
					stringvalidator.RegexMatches(consumerActionServiceBusTagsRegexp, "is not a valid tag expression"),
				},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
