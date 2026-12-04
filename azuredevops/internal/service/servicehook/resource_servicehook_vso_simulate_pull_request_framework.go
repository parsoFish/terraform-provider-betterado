package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookVsoSimulatePullRequestResource returns
// betterado_servicehook_vso_simulate_pull_request: a subscription whose consumer
// is the Azure DevOps simulation consumer (vso) and whose action simulates an
// external pull request.
func NewServicehookVsoSimulatePullRequestResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "vso_simulate_pull_request",
		ConsumerID:  "vso",
		ActionID:    "simulatePullRequest",
		Description: "Manages a service hooks subscription that simulates a pull request of an external Git provider.",
		EventTypes:  []string{"externalgit.pullrequest"},
		Inputs:      []consumerActionInput{consumerActionBusinessJustificationInput()},
	})
}
