//go:build (all || resource_serviceendpoint_npm) && !exclude_resource_serviceendpoint_npm

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const serviceEndpointNpmResourceType = "betterado_serviceendpoint_npm"

// serviceEndpointNpmSecrets are the write-only attributes the API never returns, so an import
// cannot restore them.
var serviceEndpointNpmSecrets = []string{"access_token", "password"}

// TestAccServiceEndpointNpm_basic covers the token scheme with the default description:
// apply, idempotency, import by project ID and by project name.
func TestAccServiceEndpointNpm_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := serviceEndpointNpmResourceType + ".test"

	config := hclSvcEndpointNpmResource(name, "", "http://url.com/", `access_token = "not-a-real-token"`)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(serviceEndpointNpmResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "http://url.com/"),
					resource.TestCheckResourceAttr(node, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					resource.TestCheckNoResourceAttr(node, "username"),
					captureSvcEpEvidence("acceptance-resource-serviceendpoint-npm", node),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: serviceEndpointNpmSecrets,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: serviceEndpointNpmSecrets,
			},
		},
	})
}

// TestAccServiceEndpointNpm_complete sets a non-default description and an https registry URL.
func TestAccServiceEndpointNpm_complete(t *testing.T) {
	name := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	node := serviceEndpointNpmResourceType + ".test"

	config := hclSvcEndpointNpmResource(name, description, "https://url.com/", `access_token = "not-a-real-token"`)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(serviceEndpointNpmResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
					resource.TestCheckResourceAttrSet(node, "project_id"),
					resource.TestCheckResourceAttr(node, "url", "https://url.com/"),
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "description", description),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServiceEndpointNpm_update renames the endpoint and changes its description, URL and token.
func TestAccServiceEndpointNpm_update(t *testing.T) {
	nameFirst := testutils.GenerateResourceName()
	nameSecond := testutils.GenerateResourceName()
	description := testutils.GenerateResourceName()
	node := serviceEndpointNpmResourceType + ".test"

	first := hclSvcEndpointNpmResource(nameFirst, "", "http://url.com/", `access_token = "not-a-real-token"`)
	second := hclSvcEndpointNpmResource(nameSecond, description, "https://url.com/2", `access_token = "not-a-real-token-2"`)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(serviceEndpointNpmResourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, nameFirst),
					resource.TestCheckResourceAttr(node, "service_endpoint_name", nameFirst),
				),
			},
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, nameSecond),
					resource.TestCheckResourceAttr(node, "url", "https://url.com/2"),
					resource.TestCheckResourceAttr(node, "service_endpoint_name", nameSecond),
					resource.TestCheckResourceAttr(node, "description", description),
					resource.TestCheckResourceAttr(node, "access_token", "not-a-real-token-2"),
				),
			},
			{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServiceEndpointNpm_usernamePassword covers the UsernamePassword scheme: apply, idempotency,
// a credential update, import, and the switch to the Token scheme.
func TestAccServiceEndpointNpm_usernamePassword(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := serviceEndpointNpmResourceType + ".test"

	first := hclSvcEndpointNpmResource(name, "first description", "https://first.url.com/", `username = "first-user"
  password = "not-a-real-password"`)
	second := hclSvcEndpointNpmResource(name, "second description", "https://second.url.com/", `username = "second-user"
  password = "not-a-real-password-2"`)
	token := hclSvcEndpointNpmResource(name, "second description", "https://second.url.com/", `access_token = "not-a-real-token"`)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(serviceEndpointNpmResourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckServiceEndpointExistsWithName(node, name),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "url", "https://first.url.com/"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckNoResourceAttr(node, "access_token"),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "username", "second-user"),
					resource.TestCheckResourceAttr(node, "password", "not-a-real-password-2"),
					resource.TestCheckResourceAttr(node, "url", "https://second.url.com/"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
				),
			},
			{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: serviceEndpointNpmSecrets,
			},
			{
				Config: token,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					resource.TestCheckResourceAttr(node, "access_token", "not-a-real-token"),
				),
			},
			{Config: token, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServiceEndpointNpm_RequiresImportErrorStep checks that a second endpoint with the
// same name in the project is refused by the service.
func TestAccServiceEndpointNpm_RequiresImportErrorStep(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := serviceEndpointNpmResourceType + ".test"

	config := hclSvcEndpointNpmResource(name, "", "http://url.com/", `access_token = "not-a-real-token"`)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(serviceEndpointNpmResourceType),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  testutils.CheckServiceEndpointExistsWithName(node, name),
			},
			{
				Config: config + `
resource "betterado_serviceendpoint_npm" "import" {
  project_id            = betterado_serviceendpoint_npm.test.project_id
  service_endpoint_name = betterado_serviceendpoint_npm.test.service_endpoint_name
  url                   = betterado_serviceendpoint_npm.test.url
  access_token          = "not-a-real-token"
}
`,
				ExpectError: regexp.MustCompile(fmt.Sprintf(`(?s)Service\s+connection\s+with\s+name\s+%s\s+already\s+exists`, regexp.QuoteMeta(name))),
			},
		},
	})
}

// TestAccServiceEndpointNpm_authenticationValidation checks the plan-time rejection of a
// configuration without, or with conflicting, authentication.
func TestAccServiceEndpointNpm_authenticationValidation(t *testing.T) {
	cases := map[string]struct {
		auth  string
		match string
	}{
		"none":                 {auth: "", match: `(?s)Missing\s+Attribute\s+Configuration`},
		"token and username":   {auth: "access_token = \"t\"\n  username = \"u\"\n  password = \"p\"", match: `(?s)Invalid\s+Attribute\s+Combination`},
		"username no password": {auth: "username = \"u\"", match: `(?s)Invalid\s+Attribute\s+Combination`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testutils.PreCheck(t, nil) },
				ProtoV6ProviderFactories: testutils.GetProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: fmt.Sprintf(`
resource "betterado_serviceendpoint_npm" "test" {
  project_id            = "00000000-0000-0000-0000-000000000001"
  service_endpoint_name = "validation"
  url                   = "https://url.com/"
  %s
}
`, tc.auth),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(tc.match),
					},
				},
			})
		})
	}
}

// hclSvcEndpointNpmResource returns HCL for an npm endpoint in the shared fixture project; an
// empty description leaves the attribute unset, authLines is the authentication attribute(s).
func hclSvcEndpointNpmResource(serviceEndpointName, description, url, authLines string) string {
	descriptionLine := ""
	if description != "" {
		descriptionLine = fmt.Sprintf("description           = %q", description)
	}
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_npm" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[2]q
  url                   = %[3]q
  %[4]s
  %[5]s
}
`, SharedFixtureProjectName, serviceEndpointName, url, descriptionLine, authLines)
}
