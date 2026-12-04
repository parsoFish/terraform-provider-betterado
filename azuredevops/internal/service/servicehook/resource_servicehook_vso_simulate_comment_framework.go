package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookVsoSimulateCommentResource returns
// betterado_servicehook_vso_simulate_comment: a subscription whose consumer is the
// Azure DevOps simulation consumer (vso) and whose action simulates a comment on an external pull request.
func NewServicehookVsoSimulateCommentResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "vso_simulate_comment",
		ConsumerID:  "vso",
		ActionID:    "simulateComment",
		Description: "Manages a service hooks subscription that simulates a comment on an external Git pull request.",
		EventTypes:  []string{"externalgit.issuecomment"},
		Inputs:      []consumerActionInput{consumerActionBusinessJustificationInput()},
	})
}
