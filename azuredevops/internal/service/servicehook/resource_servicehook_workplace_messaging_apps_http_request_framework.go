package servicehook

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// workplaceMessagingAppsHTTPHeadersRegexp is the rule of the httpHeaders input:
// one `name:value` header per line, a name having no whitespace or colon.
var workplaceMessagingAppsHTTPHeadersRegexp = regexp.MustCompile(`^([^:\s]+:.*\n*)*$`)

// NewServicehookWorkplaceMessagingAppsHTTPRequestResource returns
// betterado_servicehook_workplace_messaging_apps_http_request: a subscription
// whose consumer is Workplace Messaging Apps and whose action sends an HTTP
// request. The action supports every event type of every publisher.
func NewServicehookWorkplaceMessagingAppsHTTPRequestResource() resource.Resource {
	basicAuth := []validator.String{
		stringvalidator.LengthBetween(1, consumerActionBasicAuthMaxLength),
		stringvalidator.RegexMatches(consumerActionNoWhitespaceRegexp, "must not contain whitespace"),
	}
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "workplace_messaging_apps_http_request",
		ConsumerID:  "workplaceMessagingApps",
		ActionID:    "httpRequest",
		Description: "Manages a service hooks subscription that sends an HTTP request to a workplace messaging app.",
		Inputs: []consumerActionInput{
			{
				Attr:        "url",
				Key:         "url",
				Description: "The URL to which an HTTP POST will be sent.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL"),
				},
			},
			{
				Attr:        "basic_auth_username",
				Key:         "basicAuthUsername",
				Description: "The username for standard HTTP authentication. Basic authentication sends credentials unencrypted, so use an `https` URL.",
				Validators:  basicAuth,
			},
			{
				Attr:        "basic_auth_password",
				Key:         "basicAuthPassword",
				Description: "The password for standard HTTP authentication.",
				Sensitive:   true,
				Validators:  basicAuth,
			},
			{
				Attr:        "http_headers",
				Key:         "httpHeaders",
				Description: "HTTP headers to send with the request, one `name:value` pair per line.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(workplaceMessagingAppsHTTPHeadersRegexp, "must be one `name:value` header per line, a name having no whitespace or colon"),
				},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
