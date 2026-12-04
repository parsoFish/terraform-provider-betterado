package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookVsoSimulateCodePushResource returns
// betterado_servicehook_vso_simulate_code_push: a subscription whose consumer is the
// Azure DevOps simulation consumer (vso) and whose action simulates an external code push.
func NewServicehookVsoSimulateCodePushResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "vso_simulate_code_push",
		ConsumerID:  "vso",
		ActionID:    "simulateCodePush",
		Description: "Manages a service hooks subscription that simulates a push of code to an external Git repository.",
		EventTypes:  []string{"externalgit.push"},
		Inputs:      []consumerActionInput{consumerActionBusinessJustificationInput()},
	})
}
