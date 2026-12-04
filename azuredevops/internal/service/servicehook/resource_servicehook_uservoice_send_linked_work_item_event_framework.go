package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookUservoiceSendLinkedWorkItemEventResource returns
// betterado_servicehook_uservoice_send_linked_work_item_event: a subscription
// whose consumer is UserVoice and whose action sends a linked work item event.
func NewServicehookUservoiceSendLinkedWorkItemEventResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "uservoice_send_linked_work_item_event",
		ConsumerID:  "userVoice",
		ActionID:    "sendLinkedWorkItemEvent",
		Description: "Manages a service hooks subscription that sends a linked work item event to UserVoice.",
		EventTypes:  []string{"workitem.created", "workitem.updated"},
		Inputs: []consumerActionInput{
			{
				Attr:        "url",
				Key:         "url",
				Description: "The URL to which the linked work item event is sent.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL"),
				},
			},
			{
				Attr:        "auth_token",
				Key:         "authToken",
				Description: "The authorization token to use while sending the event to UserVoice.",
				Required:    true,
				Sensitive:   true,
				Validators:  consumerActionNonEmptyString(),
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
