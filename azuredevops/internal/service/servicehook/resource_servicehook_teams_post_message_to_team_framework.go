package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookTeamsPostMessageToTeamResource returns
// betterado_servicehook_teams_post_message_to_team: a subscription whose
// consumer is Microsoft Teams and whose action posts a message to a team
// through its connector.
func NewServicehookTeamsPostMessageToTeamResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "teams_post_message_to_team",
		ConsumerID:  "teams",
		ActionID:    "postMessageToTeam",
		Description: "Manages a service hooks subscription that posts a message to a Microsoft Teams team through its connector.",
		Inputs: []consumerActionInput{
			{
				Attr:        "teams_url",
				Key:         "teamsUrl",
				Description: "The Microsoft Teams connector URL to post the message to.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL"),
				},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
