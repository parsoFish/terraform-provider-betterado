package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookJenkinsTriggerGenericBuildResource returns
// betterado_servicehook_jenkins_trigger_generic_build: a subscription whose
// consumer is Jenkins and whose action triggers a named build.
func NewServicehookJenkinsTriggerGenericBuildResource() resource.Resource {
	inputs := jenkinsConnectionInputs()
	inputs = append(
		inputs,
		consumerActionInput{
			Attr:        "build_name",
			Key:         "buildName",
			Description: "The name of the Jenkins build (job) to trigger.",
			Required:    true,
			Validators:  consumerActionNonEmptyString(),
		},
		jenkinsUseTfsPluginInput(),
		consumerActionInput{
			Attr:        "build_auth_token",
			Key:         "buildAuthToken",
			Description: "The authorization token of the Jenkins project, so that only those who know it can trigger its builds remotely.",
			Sensitive:   true,
			Validators:  consumerActionNonEmptyString(),
		},
		consumerActionInput{
			Attr:        "build_parameterized",
			Key:         "buildParameterized",
			Description: "Whether the build accepts parameters (`build_params`).",
			Bool:        true,
		},
		consumerActionInput{
			Attr:        "build_params",
			Key:         "buildParams",
			Description: "The build parameters: names and values separated by a colon (`param1:value1`), one pair per line.",
			Validators: []validator.String{
				stringvalidator.RegexMatches(jenkinsBuildParamsRegexp, "must hold one `name:value` pair per line"),
			},
		},
		consumerActionBusinessJustificationInput(),
	)
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "jenkins_trigger_generic_build",
		ConsumerID:  "jenkins",
		ActionID:    "triggerGenericBuild",
		Description: "Manages a service hooks subscription that triggers a Jenkins build.",
		EventTypes: []string{
			"git.push", "git.pullrequest.merged", "build.complete", "tfvc.checkin", "ms.vss-release.deployment-completed-event",
		},
		Inputs: inputs,
	})
}
