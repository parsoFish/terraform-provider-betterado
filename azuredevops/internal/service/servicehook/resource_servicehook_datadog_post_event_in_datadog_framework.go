package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookDatadogPostEventInDatadogResource returns
// betterado_servicehook_datadog_post_event_in_datadog: a subscription whose
// consumer is Datadog and whose action posts the event to Datadog.
func NewServicehookDatadogPostEventInDatadogResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "datadog_post_event_in_datadog",
		ConsumerID:  "datadog",
		ActionID:    "postEventInDatadog",
		Description: "Manages a service hooks subscription that posts an event to Datadog.",
		Inputs: []consumerActionInput{
			{
				Attr:        "api_key",
				Key:         "apiKey",
				Description: "The API key of the Datadog account (32 letters and digits), from Integrations > APIs in the Datadog portal.",
				Required:    true,
				Sensitive:   true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(datadogAPIKeyLength, datadogAPIKeyLength),
					stringvalidator.RegexMatches(datadogAPIKeyRegexp, "must contain only letters and digits"),
				},
			},
			{
				Attr: "account_type",
				Key:  "accountType",
				Description: "The Datadog site of the account: `standard` (US, app.datadoghq.com), `eu`, `us3`, `us5`, `ap1`, `ap2` or `gov` " +
					"(Datadog for Government).",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf(datadogAccountTypes...)},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
