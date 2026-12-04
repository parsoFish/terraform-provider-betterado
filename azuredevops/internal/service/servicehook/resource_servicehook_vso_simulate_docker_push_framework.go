package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookVsoSimulateDockerPushResource returns
// betterado_servicehook_vso_simulate_docker_push: a subscription whose consumer
// is the Azure DevOps simulation consumer (vso) and whose action simulates a
// Docker Hub image push. The dockerhub publisher is served by the release host.
func NewServicehookVsoSimulateDockerPushResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "vso_simulate_docker_push",
		ConsumerID:  "vso",
		ActionID:    "simulateDockerPush",
		Description: "Manages a service hooks subscription that simulates a Docker Hub image push. The action is served by the release host.",
		EventTypes:  []string{"dockerhub.push"},
		Inputs:      []consumerActionInput{consumerActionBusinessJustificationInput()},
	})
}
