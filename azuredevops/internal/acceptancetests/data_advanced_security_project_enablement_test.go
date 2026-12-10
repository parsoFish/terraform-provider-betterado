//go:build (all || data_advanced_security_project_enablement) && !exclude_data_advanced_security_project_enablement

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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const advancedSecurityProjectDataEvidenceLabel = "acceptance-data-advanced-security-project-enablement"

// TestAccDataAdvancedSecurityProjectEnablement_read reads the Advanced Security
// status of the shared fixture project (read-only) and compares the defaults and
// the repository list with what the API returns.
func TestAccDataAdvancedSecurityProjectEnablement_read(t *testing.T) {
	node := "data.betterado_advanced_security_project_enablement.test"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_advanced_security_project_enablement" "test" {
  project_id = data.betterado_project.project.id
}
`, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(node, "is_bundled_sku"),
					resource.TestCheckResourceAttrSet(node, "enable_secret_protection_on_create"),
					resource.TestCheckResourceAttrSet(node, "enable_code_security_on_create"),
					checkAdvancedSecurityProjectMatchesTheAPI(node),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func checkAdvancedSecurityProjectMatchesTheAPI(node string) resource.TestCheckFunc {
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
		project := attrs["project_id"]
		got, err := clients.AdvancedSecurityClient.GetProjectEnablement(context.Background(), project)
		if err != nil {
			return fmt.Errorf("reading the project enablement: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(advancedSecurityProjectDataEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://advsec.dev.azure.com/", 1)+"/"+project+"/_apis/management/enablement?api-version=7.2-preview.3", got)

		if got.EnablementOnCreateSettings == nil {
			return fmt.Errorf("the API returned no on-create settings")
		}
		if want := advancedSecurityBoolText(got.EnablementOnCreateSettings.EnableCodeSecurityOnCreate); attrs["enable_code_security_on_create"] != want {
			return fmt.Errorf("enable_code_security_on_create is %q, the API returns %q", attrs["enable_code_security_on_create"], want)
		}
		if want := advancedSecurityBoolText(got.EnablementOnCreateSettings.EnableSecretProtectionOnCreate); attrs["enable_secret_protection_on_create"] != want {
			return fmt.Errorf("enable_secret_protection_on_create is %q, the API returns %q", attrs["enable_secret_protection_on_create"], want)
		}
		count, err := strconv.Atoi(attrs["repositories.#"])
		if err != nil {
			return fmt.Errorf("repositories has no count: %w", err)
		}
		if count == 0 {
			return fmt.Errorf("%s lists no repository although the project has one", node)
		}
		for i := 0; i < count; i++ {
			if p := attrs[fmt.Sprintf("repositories.%d.project_id", i)]; p != project {
				return fmt.Errorf("repository %d of %s belongs to project %q, want %q", i, node, p, project)
			}
		}
		return nil
	}
}
