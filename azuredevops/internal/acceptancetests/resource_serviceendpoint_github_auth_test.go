//go:build (all || resource_serviceendpoint_github) && !exclude_resource_serviceendpoint_github

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The auth_personal and auth_oauth block spellings, the GitHub App
// (InstallationToken) scheme and the "exactly one way of authenticating"
// validation of betterado_serviceendpoint_github. All use the shared fixture
// project and create nothing but the endpoint.

func TestAccServiceEndpointGitHub_authPersonalBlock(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "betterado_serviceendpoint_github.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			preCheckGitRepositoryWithEnvVars(t, []string{"AZDO_GITHUB_SERVICE_CONNECTION_PAT"})
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointGitHubDestroyed("betterado_serviceendpoint_github"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGitHubAuthPersonalBlock(name, "block_token_one", "first description"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(node, "auth_personal.0.personal_access_token", "block_token_one"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					testutils.CheckServiceEndpointExistsWithName(node, name),
				),
			},
			{
				Config:             hclSvcEndpointGitHubAuthPersonalBlock(name, "block_token_one", "first description"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclSvcEndpointGitHubAuthPersonalBlock(name, "block_token_two", "second description"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "auth_personal.0.personal_access_token", "block_token_two"),
				),
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(node),
				ImportStateVerifyIgnore: []string{"auth_personal", "auth_personal.#", "auth_personal.0.personal_access_token"},
			},
		},
	})
}

// TestAccServiceEndpointGitHub_authPersonalBlockFromEnvironment is the empty
// block the docs and the other fixtures use: the token comes from
// AZDO_GITHUB_SERVICE_CONNECTION_PAT.
func TestAccServiceEndpointGitHub_authPersonalBlockFromEnvironment(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "betterado_serviceendpoint_github.test"
	config := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_serviceendpoint_github" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q

  auth_personal {
  }
}
`, name, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			preCheckGitRepositoryWithEnvVars(t, []string{"AZDO_GITHUB_SERVICE_CONNECTION_PAT"})
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointGitHubDestroyed("betterado_serviceendpoint_github"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "auth_personal.#", "1"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					testutils.CheckServiceEndpointExistsWithName(node, name),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccServiceEndpointGitHub_authOAuthBlock(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "betterado_serviceendpoint_github.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			preCheckGitRepositoryWithEnvVars(t, []string{"AZDO_GITHUB_SERVICE_CONNECTION_PAT"})
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointGitHubDestroyed("betterado_serviceendpoint_github"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGitHubAuthOAuthBlock(name, "oauth-config-one"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "auth_oauth.#", "1"),
					resource.TestCheckResourceAttr(node, "auth_oauth.0.oauth_configuration_id", "oauth-config-one"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "OAuth"),
					testutils.CheckServiceEndpointExistsWithName(node, name),
				),
			},
			{
				Config:             hclSvcEndpointGitHubAuthOAuthBlock(name, "oauth-config-one"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclSvcEndpointGitHubAuthOAuthBlock(name, "oauth-config-two"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "auth_oauth.0.oauth_configuration_id", "oauth-config-two"),
				),
			},
		},
	})
}

// TestAccServiceEndpointGitHub_installationToken sets the GitHub App
// (InstallationToken) scheme: installation_name and app_configuration_id. The
// service validates the installation against GitHub ("The provided
// Installation id (IdToken) for this endpoint is invalid"), so the test needs
// an organisation where the Azure Pipelines GitHub App is installed and skips
// without it.
func TestAccServiceEndpointGitHub_installationToken(t *testing.T) {
	installationName := os.Getenv("AZDO_TEST_GITHUB_APP_INSTALLATION_NAME")
	configurationID := os.Getenv("AZDO_TEST_GITHUB_APP_CONFIGURATION_ID")
	if installationName == "" || configurationID == "" {
		t.Skip("AZDO_TEST_GITHUB_APP_INSTALLATION_NAME / AZDO_TEST_GITHUB_APP_CONFIGURATION_ID not set: needs the Azure Pipelines GitHub App installed on a GitHub account")
	}
	name := testutils.GenerateResourceName()
	node := "betterado_serviceendpoint_github.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			preCheckGitRepositoryWithEnvVars(t, []string{"AZDO_GITHUB_SERVICE_CONNECTION_PAT"})
		},
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointGitHubDestroyed("betterado_serviceendpoint_github"),
		Steps: []resource.TestStep{
			{
				Config: hclSvcEndpointGitHubInstallation(name, installationName, configurationID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "installation_name", installationName),
					resource.TestCheckResourceAttr(node, "app_configuration_id", configurationID),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "InstallationToken"),
					testutils.CheckServiceEndpointExistsWithName(node, name),
				),
			},
			{
				Config:             hclSvcEndpointGitHubInstallation(name, installationName, configurationID),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
			},
		},
	})
}

// TestAccServiceEndpointGitHub_authenticationIsValidated needs no API write:
// every step fails at validation, before any endpoint is created.
func TestAccServiceEndpointGitHub_authenticationIsValidated(t *testing.T) {
	const project = "00000000-0000-0000-0000-000000000000"
	hcl := func(body string) string {
		return fmt.Sprintf(`
resource "betterado_serviceendpoint_github" "test" {
  project_id            = %q
  service_endpoint_name = "validation-only"
%s
}
`, project, body)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hcl(""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Missing authentication`),
			},
			{
				Config:      hcl(`  personal_access_token  = "t"` + "\n" + `  oauth_configuration_id = "c"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Conflicting authentication|Invalid Attribute Combination`),
			},
			{
				Config:      hcl("  auth_personal {\n    personal_access_token = \"t\"\n  }\n  auth_oauth {\n    oauth_configuration_id = \"c\"\n  }"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Conflicting authentication`),
			},
			{
				Config:      hcl(`  installation_name = "a"` + "\n" + `  personal_access_token = "t"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Conflicting authentication|Invalid Attribute Combination`),
			},
			{
				Config:      hcl(`  app_configuration_id = "a"` + "\n" + `  personal_access_token = "t"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Missing installation_name`),
			},
		},
	})
}

// ── config helpers ────────────────────────────────────────────────────────────

func hclSvcEndpointGitHubAuthPersonalBlock(name, token, description string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[4]q
}

resource "betterado_serviceendpoint_github" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  description           = %[3]q

  auth_personal {
    personal_access_token = %[2]q
  }
}
`, name, token, description, SharedFixtureProjectName)
}

func hclSvcEndpointGitHubAuthOAuthBlock(name, configurationID string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_github" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q

  auth_oauth {
    oauth_configuration_id = %[2]q
  }
}
`, name, configurationID, SharedFixtureProjectName)
}

func hclSvcEndpointGitHubInstallation(name, installationName, configurationID string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[4]q
}

resource "betterado_serviceendpoint_github" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[1]q
  installation_name     = %[2]q
  app_configuration_id  = %[3]q
}
`, name, installationName, configurationID, SharedFixtureProjectName)
}
