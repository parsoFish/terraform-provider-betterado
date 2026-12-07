//go:build (all || resource_servicehook_azure_app_service_deploy_web_app) && !exclude_resource_servicehook_azure_app_service_deploy_web_app

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const azureAppServiceDeployWebAppType = "betterado_servicehook_azure_app_service_deploy_web_app"

func azureAppServiceDeployWebAppConfig(projectID, url, user, password, justification, status string) string {
	statusLine := ""
	if status != "" {
		statusLine = fmt.Sprintf("status       = %q", status)
	}
	return fmt.Sprintf(`
resource "betterado_servicehook_azure_app_service_deploy_web_app" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  %[6]s

  publisher_inputs = {
    projectId = %[1]q
  }

  url                    = %[2]q
  basic_auth_username    = %[3]q
  basic_auth_password    = %[4]q
  business_justification = %[5]q
}
`, projectID, url, user, password, justification, statusLine)
}

// TestAccServicehookAzureAppServiceDeployWebApp_basic covers create, read-back
// from the service, idempotency, an in-place update including the secret
// password, import, and destroy (servicehook-120).
func TestAccServicehookAzureAppServiceDeployWebApp_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	name := testutils.GenerateResourceName()
	node := azureAppServiceDeployWebAppType + ".test"
	urlA := "https://" + name + ".scm.azurewebsites.net/deploy"
	urlB := "https://" + name + "-b.scm.azurewebsites.net/deploy"

	servicehookConsumerActionTest{
		resourceType: azureAppServiceDeployWebAppType,
		node:         node,
		consumer:     "azureAppService",
		action:       "deployWebApp",
		eventType:    "git.push",
		evidence:     "acceptance-resource-servicehook-azure-app-service-deploy-web-app",
		configA:      azureAppServiceDeployWebAppConfig(projectID, urlA, "user-a", "pass-a-"+name, "first "+name, ""),
		configB:      azureAppServiceDeployWebAppConfig(projectID, urlB, "user-b", "pass-b-"+name, "second "+name, "disabledByUser"),
		checksA: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "publisher_inputs.projectId", projectID),
			resource.TestCheckResourceAttr(node, "url", urlA),
			resource.TestCheckResourceAttr(node, "basic_auth_username", "user-a"),
			resource.TestCheckResourceAttr(node, "basic_auth_password", "pass-a-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "first "+name),
		},
		checksB: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(node, "url", urlB),
			resource.TestCheckResourceAttr(node, "basic_auth_username", "user-b"),
			resource.TestCheckResourceAttr(node, "basic_auth_password", "pass-b-"+name),
			resource.TestCheckResourceAttr(node, "business_justification", "second "+name),
		},
		serviceA:     map[string]string{"url": urlA, "basicAuthUsername": "user-a", "businessJustification": "first " + name},
		serviceB:     map[string]string{"url": urlB, "basicAuthUsername": "user-b", "businessJustification": "second " + name},
		importKeys:   []string{"url", "basic_auth_username"},
		importIgnore: []string{"basic_auth_password"},
	}.run(t)
}

// TestAccServicehookAzureAppServiceDeployWebApp_planValidation covers the
// plan-time rejection of a URL without a scheme and of a username with a space.
func TestAccServicehookAzureAppServiceDeployWebApp_planValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_servicehook_azure_app_service_deploy_web_app" "test" {
  publisher_id = "tfs"
  event_type   = "git.push"
  url          = "example.com/deploy"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)absolute http or https URL`),
			},
			{
				Config: `
resource "betterado_servicehook_azure_app_service_deploy_web_app" "test" {
  publisher_id        = "tfs"
  event_type          = "git.push"
  url                 = "https://example.com/deploy"
  basic_auth_username = "a b"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)whitespace`),
			},
		},
	})
}
