package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookVsoSimulateBuildCompletionResource returns
// betterado_servicehook_vso_simulate_build_completion: a subscription whose consumer is the
// Azure DevOps simulation consumer (vso) and whose action simulates an external build completion.
func NewServicehookVsoSimulateBuildCompletionResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "vso_simulate_build_completion",
		ConsumerID:  "vso",
		ActionID:    "simulateBuildCompletion",
		Description: "Manages a service hooks subscription that simulates the completion of an external build.",
		EventTypes:  []string{"externalbuild.completed"},
		Inputs:      []consumerActionInput{consumerActionBusinessJustificationInput()},
	})
}
