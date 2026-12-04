package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookOffice365PostMessageToGroupResource returns
// betterado_servicehook_office365_post_message_to_group: a subscription whose
// consumer is Office 365 and whose action posts a message to a group through
// its connector.
func NewServicehookOffice365PostMessageToGroupResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "office365_post_message_to_group",
		ConsumerID:  "office365",
		ActionID:    "postMessageToGroup",
		Description: "Manages a service hooks subscription that posts a message to an Office 365 group through its connector.",
		Inputs: []consumerActionInput{
			{
				Attr:        "office_connector_url",
				Key:         "officeConnectorUrl",
				Description: "The Office connector URL to post the message to.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL"),
				},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
