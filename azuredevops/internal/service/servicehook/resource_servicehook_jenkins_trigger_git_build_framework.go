package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// NewServicehookJenkinsTriggerGitBuildResource returns
// betterado_servicehook_jenkins_trigger_git_build: a subscription whose
// consumer is Jenkins and whose action triggers the builds of a Git repository.
func NewServicehookJenkinsTriggerGitBuildResource() resource.Resource {
	inputs := jenkinsConnectionInputs()
	inputs = append(inputs, jenkinsUseTfsPluginInput(), consumerActionBusinessJustificationInput())
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "jenkins_trigger_git_build",
		ConsumerID:  "jenkins",
		ActionID:    "triggerGitBuild",
		Description: "Manages a service hooks subscription that triggers the Jenkins builds of a Git repository.",
		EventTypes:  []string{"git.push", "git.pullrequest.merged"},
		Inputs:      inputs,
	})
}
