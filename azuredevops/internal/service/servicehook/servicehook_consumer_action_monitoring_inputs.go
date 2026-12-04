package servicehook

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// Limits and shapes the service hooks service puts on the inputs of the
// Datadog, Grafana and Jenkins consumers.
const (
	datadogAPIKeyLength = 32
	// jenkinsBuildParamsPattern is the pattern the service gives the build
	// parameters input: one `name:value` pair per line.
	jenkinsBuildParamsPattern = `^((.+?)(\s*):(.*)[\r\n\f]?)+$`
)

var (
	// datadogAPIKeyRegexp is the shape of a Datadog API key.
	datadogAPIKeyRegexp = regexp.MustCompile(`^[a-zA-Z0-9]+$`)
	// jenkinsBuildParamsRegexp is jenkinsBuildParamsPattern, compiled.
	jenkinsBuildParamsRegexp = regexp.MustCompile(jenkinsBuildParamsPattern)
)

// datadogAccountTypes are the Datadog sites the action can post to.
var datadogAccountTypes = []string{"standard", "eu", "us3", "us5", "ap1", "ap2", "gov"}

// httpURLInput is a required consumer-level input that holds an http or https URL.
func httpURLInput(attr, key, description string) consumerActionInput {
	return consumerActionInput{
		Attr:        attr,
		Key:         key,
		Description: description,
		Required:    true,
		Validators: []validator.String{
			stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL"),
		},
	}
}

// jenkinsConnectionInputs are the consumer-level inputs of both Jenkins actions.
func jenkinsConnectionInputs() []consumerActionInput {
	return []consumerActionInput{
		httpURLInput("server_base_url", "serverBaseUrl", "The base URL that hosts the Jenkins server."),
		{
			Attr:        "username",
			Key:         "username",
			Description: "The Jenkins user name of a user who is allowed to trigger the build.",
			Required:    true,
			Validators:  consumerActionNonEmptyString(),
		},
		{
			Attr:        "password",
			Key:         "password",
			Description: "The user's Jenkins API token (or, for Jenkins before 1.426, the user's password).",
			Required:    true,
			Sensitive:   true,
			Validators:  consumerActionNonEmptyString(),
		},
	}
}

// jenkinsUseTfsPluginInput is the integration level both Jenkins actions take.
func jenkinsUseTfsPluginInput() consumerActionInput {
	return consumerActionInput{
		Attr:        "use_tfs_plugin",
		Key:         "useTfsPlugin",
		Description: "The integration level: `built-in` uses the Jenkins API, any other value the extended integration of the Azure DevOps Server Plugin installed on the Jenkins server. The service uses `built-in` when unset.",
		Validators:  consumerActionNonEmptyString(),
	}
}
