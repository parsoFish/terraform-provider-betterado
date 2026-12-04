package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookSlackPostMessageToChannelResource returns
// betterado_servicehook_slack_post_message_to_channel: a subscription whose
// consumer is Slack and whose action posts a message to a channel.
func NewServicehookSlackPostMessageToChannelResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "slack_post_message_to_channel",
		ConsumerID:  "slack",
		ActionID:    "postMessageToChannel",
		Description: "Manages a service hooks subscription that posts a message to a Slack channel.",
		Inputs: []consumerActionInput{
			{
				Attr:        "url",
				Key:         "url",
				Description: "The Slack-provided webhook URL to which an HTTP POST will be sent.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL"),
				},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
