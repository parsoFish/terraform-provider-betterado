//go:build all || data_advanced_security_organization_enablement || data_advanced_security_project_enablement || data_advanced_security_repository_enablement || resource_advanced_security_organization_enablement || resource_advanced_security_project_enablement || resource_advanced_security_repository_enablement || data_file_containers || data_file_container_items

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// censusLongtail01SharedProjectID resolves the ID of the shared fixture project
// through the API, for tests that need it before their configuration is built.
func censusLongtail01SharedProjectID(t *testing.T) string {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{ProjectId: converter.String(SharedFixtureProjectName)})
	if err != nil || project == nil || project.Id == nil {
		t.Fatalf("looking up the shared fixture project %q: %v", SharedFixtureProjectName, err)
	}
	return project.Id.String()
}

// advancedSecurityBoolText renders an optional API boolean as the attribute
// text of a state: "" for a value the service leaves unset.
func advancedSecurityBoolText(v *bool) string {
	if v == nil {
		return ""
	}
	return strconv.FormatBool(*v)
}

// checkAdvancedSecurityRepositoryMatchesTheAPI compares the settings of a
// repository (data source or resource) with what the API returns and stores the
// response as live evidence.
func checkAdvancedSecurityRepositoryMatchesTheAPI(node, evidenceLabel string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		project, repository := attrs["project_id"], attrs["repository_id"]
		got, err := clients.AdvancedSecurityClient.GetRepositoryEnablement(context.Background(), project, repository)
		if err != nil {
			return fmt.Errorf("reading the repository enablement: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(evidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://advsec.dev.azure.com/", 1)+
				"/"+project+"/_apis/management/repositories/"+repository+"/enablement?api-version=7.2-preview.3", got)

		if got.SecretProtectionFeatures == nil || got.CodeSecurityFeatures == nil {
			return fmt.Errorf("the API returned no feature blocks")
		}
		code := got.CodeSecurityFeatures
		for attr, want := range map[string]string{
			"secret_protection_enabled":             advancedSecurityBoolText(got.SecretProtectionFeatures.SecretProtectionEnabled),
			"code_security_enabled":                 advancedSecurityBoolText(code.CodeSecurityEnabled),
			"dependabot_enabled":                    advancedSecurityBoolText(code.DependabotEnabled),
			"dependency_scanning_injection_enabled": advancedSecurityBoolText(code.DependencyScanningInjectionEnabled),
			"codeql_enabled":                        advancedSecurityBoolText(code.CodeQLEnabled),
			"autofix_enabled":                       advancedSecurityBoolText(code.AutofixEnabled),
			"malware_alerts_enabled":                advancedSecurityBoolText(code.MalwareAlertsEnabled),
			"is_bundled_sku":                        advancedSecurityBoolText(got.IsBundledSKU),
		} {
			if attrs[attr] != want {
				return fmt.Errorf("%s of %s is %q, the API returns %q", attr, node, attrs[attr], want)
			}
		}
		return nil
	}
}

// advancedSecurityBillingEnvVar opts a test in to the settings that bill the
// organisation per active committer. They need an Azure subscription linked to
// the organisation, so no run enables them unless an operator asks.
const advancedSecurityBillingEnvVar = "AZDO_TEST_ADVSEC_BILLING_OK"

func hclAdvancedSecurityRepositoryFixture(repoName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

resource "betterado_git_repository" "repo" {
  project_id = data.betterado_project.project.id
  name       = %q
  initialization {
    init_type = "Clean"
  }
}
`, SharedFixtureProjectName, repoName)
}
