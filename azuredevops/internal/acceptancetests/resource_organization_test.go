//go:build (all || resource_organization) && !exclude_resource_organization

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// hclOrganizationAccountAdopted adopts the organization the provider is
// configured for. The name comes from the data source, so the test never holds
// the real name.
func hclOrganizationAccountAdopted() string {
	return `
data "betterado_organization" "me" {}

resource "betterado_organization" "test" {
  name = data.betterado_organization.me.name
}
`
}

// hclOrganizationAccountWrongName asks for a name that is not the
// organization's own, which the resource refuses.
func hclOrganizationAccountWrongName(name string) string {
	return fmt.Sprintf(`
resource "betterado_organization" "test" {
  name = %q
}
`, name)
}

// TestAccOrganizationResource_adoptsTheOrganization adopts the organization the
// provider is configured for, reads every attribute back, imports it by id and
// destroys it. The resource has no write path: apply and destroy send nothing
// but GETs, so the organization is never changed, and the destroy check proves
// it is still there.
func TestAccOrganizationResource_adoptsTheOrganization(t *testing.T) {
	const tfNode = "betterado_organization.test"
	const dsNode = "data.betterado_organization.me"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkOrganizationAccountStillExists,
		Steps: []resource.TestStep{
			{
				Config: hclOrganizationAccountAdopted(),
				Check: resource.ComposeTestCheckFunc(
					organizationAccountCheckSet(tfNode),
					resource.TestCheckResourceAttrPair(tfNode, "id", dsNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "name", dsNode, "name"),
					resource.TestCheckResourceAttrPair(tfNode, "type", dsNode, "type"),
					resource.TestCheckResourceAttrPair(tfNode, "preferred_region", dsNode, "preferred_region"),
					resource.TestCheckResourceAttrPair(tfNode, "collections.0.id", dsNode, "collections.0.id"),
					organizationAccountMatchesLive(tfNode),
					organizationAccountCaptureEvidence("resource-organization", tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclOrganizationAccountAdopted(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by organization id.
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccOrganizationResource_refusesAnotherName: nothing in the resource can
// create or rename an organization, so a name that is not the organization's own
// is an error, not a change.
func TestAccOrganizationResource_refusesAnotherName(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkOrganizationAccountStillExists,
		Steps: []resource.TestStep{
			{
				Config:      hclOrganizationAccountWrongName(testutils.GenerateResourceName()),
				ExpectError: regexp.MustCompile(`(?s)is\s+not\s+the\s+organization`),
			},
		},
	})
}

// organizationAccountMatchesLive compares the state with a GET issued by the test.
func organizationAccountMatchesLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		live, err := organizationAccountDirectGet()
		if err != nil {
			return fmt.Errorf("reading Organizations/Me: %w", err)
		}
		if rs.Primary.ID != live["id"] || rs.Primary.Attributes["name"] != live["name"] {
			return fmt.Errorf("state does not match the organization the API returns")
		}
		return nil
	}
}

// checkOrganizationAccountStillExists: destroying the resource must leave the
// organization in place.
func checkOrganizationAccountStillExists(_ *terraform.State) error {
	return testutils.EventuallyGone(func() error {
		if _, err := organizationAccountDirectGet(); err != nil {
			return fmt.Errorf("the organization is not readable after destroy: %w", err)
		}
		return nil
	})
}
