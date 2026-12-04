//go:build (all || data_organization) && !exclude_data_organization

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccOrganizationDataSource_readsTheOrganization reads the account-level
// organization (Organizations/Me). It is a pure read: nothing is created or
// written. No value is asserted by content, because they identify a real
// organization; each is checked to be set, or compared with a value read from
// another endpoint at run time.
func TestAccOrganizationDataSource_readsTheOrganization(t *testing.T) {
	const tfNode = "data.betterado_organization.test"
	const configNode = "data.betterado_client_config.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_organization" "test" {}

data "betterado_client_config" "test" {}
`,
				Check: resource.ComposeTestCheckFunc(
					organizationAccountCheckSet(tfNode),
					// The organization is the one the provider is configured for,
					// and its collection is the one client_config reads.
					resource.TestCheckResourceAttrPair(tfNode, "name", configNode, "name"),
					resource.TestCheckResourceAttrPair(tfNode, "collections.0.id", configNode, "id"),
					organizationAccountCaptureEvidence("data-organization", tfNode),
				),
			},
		},
	})
}
