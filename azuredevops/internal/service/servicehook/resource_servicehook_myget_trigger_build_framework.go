package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookMygetTriggerBuildResource returns
// betterado_servicehook_myget_trigger_build: a subscription whose consumer is
// MyGet and whose action triggers a build on a feed.
func NewServicehookMygetTriggerBuildResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "myget_trigger_build",
		ConsumerID:  "myGet",
		ActionID:    "triggerBuild",
		Description: "Manages a service hooks subscription that triggers a build on a MyGet feed.",
		EventTypes:  []string{"git.push"},
		Inputs: []consumerActionInput{
			mygetFeedInput("The MyGet private or public feed where to trigger a build."),
			mygetSourceInput("build_source_id", "buildSourceId", "The MyGet build source identifier (a GUID) which defines the sources to build."),
			consumerActionBusinessJustificationInput(),
		},
	})
}
