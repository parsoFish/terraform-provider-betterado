//go:build (all || data_identity_users) && !exclude_data_identity_users

package acceptancetests

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// identityUsersDomainEnvVar names the operator-supplied Microsoft Entra tenant
// id. The data source needs an organization backed by Entra ID and a caller
// allowed to read identities across the domain; the standing organization is
// backed by Microsoft accounts and the service answers 403 there.
const identityUsersDomainEnvVar = "AZDO_TEST_IDENTITY_DOMAIN_ID"

// TestAccIdentityUsersDataSource_basic lists the user identity ids of the
// Entra tenant named by AZDO_TEST_IDENTITY_DOMAIN_ID. It skips when unset.
func TestAccIdentityUsersDataSource_basic(t *testing.T) {
	domainID := os.Getenv(identityUsersDomainEnvVar)
	if domainID == "" {
		t.Skip("Skip test due to " + identityUsersDomainEnvVar + " not set")
	}
	const node = "data.betterado_identity_users.test"
	config := fmt.Sprintf(`
data "betterado_identity_users" "test" {
  domain_id = %q
}
`, domainID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "domain_id", domainID),
					resource.TestCheckResourceAttr(node, "id", domainID),
					resource.TestCheckResourceAttrSet(node, "ids.#"),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
