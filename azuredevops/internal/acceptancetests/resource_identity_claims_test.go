//go:build (all || resource_identity_claims) && !exclude_resource_identity_claims

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Binding a claims identity adds an identity to the organization, which a
// test may not do on its own: the source identity is operator-supplied.
const (
	identityClaimsSourceEnvVar  = "AZDO_TEST_IDENTITY_CLAIMS_SOURCE_DESCRIPTOR"
	identityClaimsAccountEnvVar = "AZDO_TEST_IDENTITY_CLAIMS_ACCOUNT"
)

// TestAccIdentityClaimsResource_basic binds the claims identity named by
// AZDO_TEST_IDENTITY_CLAIMS_SOURCE_DESCRIPTOR (and optionally
// AZDO_TEST_IDENTITY_CLAIMS_ACCOUNT) and reads the identity back. It skips when
// the source identity is not supplied.
//
// The Identity API has no route that deletes an identity, so destroy removes the
// resource from state only and there is no CheckDestroy that could query a
// deletion; the test asserts the identity is still served after the binding.
func TestAccIdentityClaimsResource_basic(t *testing.T) {
	source := os.Getenv(identityClaimsSourceEnvVar)
	if source == "" {
		t.Skip("Skip test due to " + identityClaimsSourceEnvVar + " not set")
	}
	account := os.Getenv(identityClaimsAccountEnvVar)
	const node = "betterado_identity_claims.test"
	config := hclIdentityClaims(source, account)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "source_descriptor", source),
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "descriptor"),
					resource.TestCheckResourceAttrSet(node, "subject_descriptor"),
					resource.TestCheckResourceAttrSet(node, "display_name"),
					resource.TestCheckResourceAttrSet(node, "is_active"),
					checkIdentityClaimsBound(node),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            node,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"source_descriptor", "account", "provider_display_name", "mail"},
			},
		},
	})
}

func hclIdentityClaims(source, account string) string {
	if account == "" {
		return fmt.Sprintf(`
resource "betterado_identity_claims" "test" {
  source_descriptor = %[1]q
}
`, source)
	}
	return fmt.Sprintf(`
resource "betterado_identity_claims" "test" {
  source_descriptor = %[1]q
  account           = %[2]q
}
`, source, account)
}

// checkIdentityClaimsBound reads the bound identity straight from the API.
func checkIdentityClaimsBound(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the ADO client: %v", err)
		}
		found, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{IdentityId: converter.String(res.Primary.ID)})
		if err != nil {
			return fmt.Errorf("reading identity %s: %v", res.Primary.ID, err)
		}
		if found == nil || found.Descriptor == nil || *found.Descriptor != res.Primary.Attributes["descriptor"] {
			return fmt.Errorf("identity %s does not carry the descriptor %q held in state", res.Primary.ID, res.Primary.Attributes["descriptor"])
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-resource-identity-claims",
			fmt.Sprintf("%s/_apis/identities/%s?api-version=7.1-preview.1", orgURL, res.Primary.ID), found)
		return nil
	}
}
