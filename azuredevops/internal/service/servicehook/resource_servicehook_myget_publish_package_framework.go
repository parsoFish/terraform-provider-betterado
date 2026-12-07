package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookMygetPublishPackageResource returns
// betterado_servicehook_myget_publish_package: a subscription whose consumer is
// MyGet and whose action publishes the packages of a build to a feed.
func NewServicehookMygetPublishPackageResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "myget_publish_package",
		ConsumerID:  "myGet",
		ActionID:    "publishPackage",
		Description: "Manages a service hooks subscription that publishes packages to a MyGet feed.",
		EventTypes:  []string{"build.complete"},
		Inputs: []consumerActionInput{
			mygetFeedInput("The MyGet private or public feed where to publish the packages."),
			mygetSourceInput("package_source_id", "packageSourceId", "The MyGet package source identifier (a GUID) which defines the packages to publish."),
			consumerActionBusinessJustificationInput(),
		},
	})
}
