package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookAppveyorTriggerBuildResource returns betterado_servicehook_appveyor_trigger_build:
// a subscription whose consumer is AppVeyor and whose action triggers a build.
func NewServicehookAppveyorTriggerBuildResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "appveyor_trigger_build",
		ConsumerID:  "appVeyor",
		ActionID:    "triggerBuild",
		Description: "Manages a service hooks subscription that triggers a build in AppVeyor.",
		EventTypes:  []string{"git.push"},
		Inputs: []consumerActionInput{
			{
				Attr:        "webhook_id",
				Key:         "webHookId",
				Description: "The Webhook ID that uniquely identifies a project in the AppVeyor database.",
				Required:    true,
				Validators:  consumerActionNonEmptyString(),
			},
			{
				Attr:        "project_name",
				Key:         "projectName",
				Description: "The project name in AppVeyor.",
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
