package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookMobileCenterSendNotificationResource returns
// betterado_servicehook_mobile_center_send_notification: a subscription whose
// consumer is Visual Studio App Center and whose action sends a notification.
func NewServicehookMobileCenterSendNotificationResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "mobile_center_send_notification",
		ConsumerID:  "mobileCenter",
		ActionID:    "sendNotification",
		Description: "Manages a service hooks subscription that sends a notification to Visual Studio App Center.",
		EventTypes:  []string{"workitem.updated"},
		Inputs: []consumerActionInput{
			{
				Attr:        "url",
				Key:         "url",
				Description: "The App Center URL that the notification POST will be sent to.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL"),
				},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
