package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// NewServicehookAzureAppServiceDeployWebAppResource returns
// betterado_servicehook_azure_app_service_deploy_web_app: a subscription whose
// consumer is Azure App Service and whose action deploys a web app.
func NewServicehookAzureAppServiceDeployWebAppResource() resource.Resource {
	basicAuth := []validator.String{
		stringvalidator.LengthBetween(1, consumerActionBasicAuthMaxLength),
		stringvalidator.RegexMatches(consumerActionNoWhitespaceRegexp, "must not contain whitespace"),
	}
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "azure_app_service_deploy_web_app",
		ConsumerID:  "azureAppService",
		ActionID:    "deployWebApp",
		Description: "Manages a service hooks subscription that deploys a web app in Azure App Service.",
		EventTypes:  []string{"git.push"},
		Inputs: []consumerActionInput{
			{
				Attr:        "url",
				Key:         "url",
				Description: "The URL to which an HTTP POST will be sent. Using HTTP is not recommended.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(consumerActionHTTPURLRegexp, "must be an absolute http or https URL"),
				},
			},
			{
				Attr:        "basic_auth_username",
				Key:         "basicAuthUsername",
				Description: "The username for standard HTTP authentication. Basic authentication sends credentials unencrypted, so use an `https` URL.",
				Validators:  basicAuth,
			},
			{
				Attr:        "basic_auth_password",
				Key:         "basicAuthPassword",
				Description: "The password for standard HTTP authentication.",
				Sensitive:   true,
				Validators:  basicAuth,
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
