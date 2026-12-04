package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookZapierSendNotificationResource returns
// betterado_servicehook_zapier_send_notification: a subscription whose consumer
// is Zapier and whose action sends a notification to a Zap. The action supports
// every event type of every publisher.
func NewServicehookZapierSendNotificationResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "zapier_send_notification",
		ConsumerID:  "zapier",
		ActionID:    "sendNotification",
		Description: "Manages a service hooks subscription that sends a notification to a Zapier Zap.",
		Inputs: []consumerActionInput{
			{
				Attr:        "url",
				Key:         "url",
				Description: "The URL of the Zap's webhook, to which the notification is sent.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL"),
				},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
