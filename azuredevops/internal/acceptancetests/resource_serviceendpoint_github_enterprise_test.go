//go:build (all || resource_serviceendpoint_github_enterprise) && !exclude_resource_serviceendpoint_github_enterprise

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccServiceEndpointGitHubEnterprise_personalTokenBasic(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_github_enterprise"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclGithubEnterprisePersonTokenConfigBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://github.contoso.com"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
		},
	})
}

func TestAccServiceEndpointGitHubEnterprise_personalTokenUpdate(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	description := "Manage by Terraform Update"

	resourceType := "betterado_serviceendpoint_github_enterprise"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclGithubEnterprisePersonTokenConfigBasic(projectName, serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://github.contoso.com"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
				),
			}, {
				Config: hclGithubEnterprisePersonTokenConfigUpdate(projectName, serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://github.contoso.com"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
				),
			},
		},
	})
}

func TestAccServiceEndpointGitHubEnterprise_oauthBasic(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	serviceEndpointName := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_github_enterprise"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclGithubEnterpriseOauthBasic(projectName, serviceEndpointName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointName),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointName),
				),
			},
		},
	})
}

func TestAccServiceEndpointGitHubEnterprise_oauthUpdate(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()
	description := "Manage by Terraform Update"

	resourceType := "betterado_serviceendpoint_github_enterprise"
	tfSvcEpNode := resourceType + ".test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclGithubEnterpriseOauthBasic(projectName, serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
				),
			}, {
				Config: hclGithubEnterpriseOauthUpdate(projectName, serviceEndpointNameSecond, description),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", description),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
				),
			},
		},
	})
}

func TestAccServiceEndpointGitHubEnterprise_createAndUpdate(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	serviceEndpointNameFirst := testutils.GenerateResourceName()
	serviceEndpointNameSecond := testutils.GenerateResourceName()

	resourceType := "betterado_serviceendpoint_github_enterprise"
	tfSvcEpNode := resourceType + ".serviceendpoint"
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckServiceEndpointDestroyed(resourceType),
		Steps: []resource.TestStep{
			{
				Config: hclGithubEnterprisePersonalTokenWithName(projectName, serviceEndpointNameFirst),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameFirst),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://github.contoso.com"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameFirst),
				),
			}, {
				Config: hclGithubEnterprisePersonalTokenWithName(projectName, serviceEndpointNameSecond),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfSvcEpNode, "project_id"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "service_endpoint_name", serviceEndpointNameSecond),
					resource.TestCheckResourceAttr(tfSvcEpNode, "description", "Managed by Terraform"),
					resource.TestCheckResourceAttr(tfSvcEpNode, "url", "https://github.contoso.com"),
					testutils.CheckServiceEndpointExistsWithName(tfSvcEpNode, serviceEndpointNameSecond),
				),
			},
		},
	})
}

func hclGithubEnterprisePersonTokenConfigBasic(projectName string, serviceEndpointName string) string {
	projectResource := testutils.HclProjectResource(projectName)

	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_github_enterprise" "test" {
  project_id            = betterado_project.project.id
  service_endpoint_name = "%[1]s"
  url                   = "https://github.contoso.com"
  personal_access_token = "test_token_basic"
}`, serviceEndpointName)

	return fmt.Sprintf("%s\n%s", projectResource, serviceEndpointResource)
}

func hclGithubEnterprisePersonTokenConfigUpdate(projectName string, serviceEndpointName string, description string) string {
	projectResource := testutils.HclProjectResource(projectName)

	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_github_enterprise" "test" {
  project_id            = betterado_project.project.id
  service_endpoint_name = "%[1]s"
  url                   = "https://github.contoso.com"
  personal_access_token = "test_token_update"
  description           = "%[2]s"
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", projectResource, serviceEndpointResource)
}

func hclGithubEnterpriseOauthBasic(projectName string, serviceEndpointName string) string {
	projectResource := testutils.HclProjectResource(projectName)
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_github_enterprise" "test" {
  project_id             = betterado_project.project.id
  service_endpoint_name  = "%[1]s"
  url                    = "https://github.contoso.com"
  oauth_configuration_id = "00000000-0000-0000-0000-000000000000"
}`, serviceEndpointName)

	return fmt.Sprintf("%s\n%s", projectResource, serviceEndpointResource)
}

func hclGithubEnterpriseOauthUpdate(projectName string, serviceEndpointName string, description string) string {
	projectResource := testutils.HclProjectResource(projectName)
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_github_enterprise" "test" {
  project_id             = betterado_project.project.id
  service_endpoint_name  = "%[1]s"
  url                    = "https://github.contoso.com"
  oauth_configuration_id = "00000000-0000-0000-0000-000000000000"
  description            = "%[2]s"
}`, serviceEndpointName, description)

	return fmt.Sprintf("%s\n%s", projectResource, serviceEndpointResource)
}

func hclGithubEnterprisePersonalTokenWithName(projectName string, serviceEndpointName string) string {
	projectResource := testutils.HclProjectResource(projectName)
	serviceEndpointResource := fmt.Sprintf(`
resource "betterado_serviceendpoint_github_enterprise" "serviceendpoint" {
  project_id            = betterado_project.project.id
  service_endpoint_name = "%[1]s"
  url                   = "https://github.contoso.com"
  personal_access_token = "hcl_test_token_basic"
}`, serviceEndpointName)

	return fmt.Sprintf("%s\n%s", projectResource, serviceEndpointResource)
}

const svcEpGitHubEnterpriseEvidenceLabel = "acceptance-resource-serviceendpoint_github_enterprise"

// checkSvcEpGitHubEnterpriseAPI reads the endpoint from the API and asserts its
// authorization scheme, its acceptUntrustedCerts data key and, when wantUsername
// is not empty, the username parameter.
func checkSvcEpGitHubEnterpriseAPI(tfNode, wantScheme, wantUntrustedCerts, wantUsername string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, ep, ok := fetchSvcEpForEvidence(s, tfNode)
		if !ok {
			return fmt.Errorf("could not read the service endpoint behind %s from the API", tfNode)
		}
		if ep.Type == nil || *ep.Type != "githubenterprise" {
			return fmt.Errorf("endpoint type = %v, want githubenterprise", ep.Type)
		}
		if ep.Authorization == nil || ep.Authorization.Scheme == nil || *ep.Authorization.Scheme != wantScheme {
			return fmt.Errorf("authorization scheme = %v, want %s", ep.Authorization, wantScheme)
		}
		if ep.Data == nil || (*ep.Data)["acceptUntrustedCerts"] != wantUntrustedCerts {
			return fmt.Errorf("data acceptUntrustedCerts = %v, want %s", ep.Data, wantUntrustedCerts)
		}
		if wantUsername != "" {
			if ep.Authorization.Parameters == nil || (*ep.Authorization.Parameters)["username"] != wantUsername {
				return fmt.Errorf("authorization username = %v, want %s", ep.Authorization.Parameters, wantUsername)
			}
		}
		return nil
	}
}

// TestAccServiceEndpointGitHubEnterprise_basicAuthImport covers the
// UsernamePassword scheme and accept_untrusted_certs: apply with non-default
// values (asserted on the API), idempotency, an update of every one of them,
// then import by project ID and by project name (the password is write-only).
func TestAccServiceEndpointGitHubEnterprise_basicAuthImport(t *testing.T) {
	name := testutils.GenerateResourceName()
	updatedName := name + "-upd"
	resourceType := "betterado_serviceendpoint_github_enterprise"
	node := resourceType + ".test"

	first := hclSvcEpGitHubEnterpriseBasicAuth(name, "first-user", "first-password", "first description", true)
	updated := hclSvcEpGitHubEnterpriseBasicAuth(updatedName, "second-user", "second-password", "second description", false)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", name),
					resource.TestCheckResourceAttr(node, "url", "https://github.contoso.com"),
					resource.TestCheckResourceAttr(node, "username", "first-user"),
					resource.TestCheckResourceAttr(node, "password", "first-password"),
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "UsernamePassword"),
					checkSvcEpGitHubEnterpriseAPI(node, "UsernamePassword", "true", "first-user"),
					captureSvcEpEvidence(svcEpGitHubEnterpriseEvidenceLabel, node),
				),
			},
			{
				Config:             first,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "service_endpoint_name", updatedName),
					resource.TestCheckResourceAttr(node, "username", "second-user"),
					resource.TestCheckResourceAttr(node, "password", "second-password"),
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "false"),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					checkSvcEpGitHubEnterpriseAPI(node, "UsernamePassword", "false", "second-user"),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"password"},
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportIDByProjectName(node),
				ImportStateVerifyIgnore: []string{"password"},
			},
		},
	})
}

// TestAccServiceEndpointGitHubEnterprise_tokenToOAuthImport applies a token
// endpoint with accept_untrusted_certs set, switches it to OAuth in place, and
// imports it after each step (the token is write-only).
func TestAccServiceEndpointGitHubEnterprise_tokenToOAuthImport(t *testing.T) {
	name := testutils.GenerateResourceName()
	resourceType := "betterado_serviceendpoint_github_enterprise"
	node := resourceType + ".test"

	token := hclSvcEpGitHubEnterpriseAuth(name, `personal_access_token = "test_token_import"`, true)
	oauth := hclSvcEpGitHubEnterpriseAuth(name, `oauth_configuration_id = "00000000-0000-0000-0000-000000000000"`, false)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSvcEpGoneEventually(resourceType),
		Steps: []resource.TestStep{
			{
				Config: token,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "true"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "Token"),
					checkSvcEpGitHubEnterpriseAPI(node, "Token", "true", ""),
				),
			},
			{
				Config:             token,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"personal_access_token"},
			},
			{
				Config: oauth,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "accept_untrusted_certs", "false"),
					resource.TestCheckResourceAttr(node, "authorization.scheme", "OAuth2"),
					resource.TestCheckResourceAttr(node, "oauth_configuration_id", "00000000-0000-0000-0000-000000000000"),
					resource.TestCheckNoResourceAttr(node, "personal_access_token"),
					checkSvcEpGitHubEnterpriseAPI(node, "OAuth2", "false", ""),
				),
			},
			{
				Config:             oauth,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The service returns no url for an OAuth endpoint whose configuration
				// id does not resolve to a real OAuth configuration (this fixture's
				// id is a placeholder), so url cannot be read back after import.
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       svcEpImportID(node),
				ImportStateVerifyIgnore: []string{"url"},
			},
		},
	})
}

// TestAccServiceEndpointGitHubEnterprise_requiresOneAuthMethod verifies the
// schema rejects a configuration with no authentication method (the provider no
// longer falls back to an InstallationToken scheme), or with an incomplete or
// conflicting one, before anything is created.
func TestAccServiceEndpointGitHubEnterprise_requiresOneAuthMethod(t *testing.T) {
	name := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclSvcEpGitHubEnterpriseAuth(name, "", false),
				ExpectError: regexp.MustCompile(`(?s)Missing Attribute Configuration.*personal_access_token`),
			},
			{
				Config:      hclSvcEpGitHubEnterpriseAuth(name, `username = "u"`, false),
				ExpectError: regexp.MustCompile(`(?s)password`),
			},
			{
				Config:      hclSvcEpGitHubEnterpriseAuth(name, "personal_access_token = \"t\"\n  username = \"u\"\n  password = \"p\"", false),
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
		},
	})
}

// hclSvcEpGitHubEnterpriseAuth returns HCL for a GitHub Enterprise endpoint in
// the shared fixture project with the given authentication lines.
func hclSvcEpGitHubEnterpriseAuth(serviceEndpointName, authLines string, acceptUntrustedCerts bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[3]q
}

resource "betterado_serviceendpoint_github_enterprise" "test" {
  project_id             = data.betterado_project.test.id
  service_endpoint_name  = %[1]q
  url                    = "https://github.contoso.com"
  accept_untrusted_certs = %[4]t
  %[2]s
}
`, serviceEndpointName, authLines, SharedFixtureProjectName, acceptUntrustedCerts)
}

// hclSvcEpGitHubEnterpriseBasicAuth returns HCL for a GitHub Enterprise
// endpoint using username and password in the shared fixture project.
func hclSvcEpGitHubEnterpriseBasicAuth(serviceEndpointName, username, password, description string, acceptUntrustedCerts bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[6]q
}

resource "betterado_serviceendpoint_github_enterprise" "test" {
  project_id             = data.betterado_project.test.id
  service_endpoint_name  = %[1]q
  url                    = "https://github.contoso.com"
  username               = %[2]q
  password               = %[3]q
  description            = %[4]q
  accept_untrusted_certs = %[5]t
}
`, serviceEndpointName, username, password, description, acceptUntrustedCerts, SharedFixtureProjectName)
}
