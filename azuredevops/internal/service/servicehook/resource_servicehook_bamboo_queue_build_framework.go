package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookBambooQueueBuildResource returns
// betterado_servicehook_bamboo_queue_build: a subscription whose consumer is
// Bamboo and whose action queues a build of a plan.
func NewServicehookBambooQueueBuildResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "bamboo_queue_build",
		ConsumerID:  "bamboo",
		ActionID:    "queueBuild",
		Description: "Manages a service hooks subscription that queues a build of a Bamboo plan.",
		EventTypes:  []string{"git.push", "build.complete", "tfvc.checkin"},
		Inputs: []consumerActionInput{
			{
				Attr:        "server_base_url",
				Key:         "serverBaseUrl",
				Description: "The base URL of the Bamboo server, for example `https://bamboo.example.com`. An HTTPS endpoint is recommended: the event payload can carry private data.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL")},
			},
			{
				Attr:        "username",
				Key:         "username",
				Description: "The user name to sign in to Bamboo with.",
				Required:    true,
				Validators:  consumerActionNonEmptyString(),
			},
			{
				Attr:        "password",
				Key:         "password",
				Description: "The password of `username`.",
				Required:    true,
				Sensitive:   true,
				Validators:  consumerActionNonEmptyString(),
			},
			{
				Attr:        "plan_name",
				Key:         "planName",
				Description: "The name of the plan to queue.",
				Required:    true,
				Validators:  consumerActionNonEmptyString(),
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
