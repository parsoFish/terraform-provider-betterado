package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookVsoSimulateAcrPushResource returns
// betterado_servicehook_vso_simulate_acr_push: a subscription whose consumer is the
// Azure DevOps simulation consumer (vso) and whose action simulates an Azure Container Registry push.
func NewServicehookVsoSimulateAcrPushResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "vso_simulate_acr_push",
		ConsumerID:  "vso",
		ActionID:    "simulateACRPush",
		Description: "Manages a service hooks subscription that simulates an Azure Container Registry image push. The action is served by the release host.",
		EventTypes:  []string{"acr.push"},
		Inputs:      []consumerActionInput{consumerActionBusinessJustificationInput()},
	})
}
