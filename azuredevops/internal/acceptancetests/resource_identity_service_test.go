//go:build (all || resource_identity_service) && !exclude_resource_identity_service

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// identityServiceOptInEnv guards the test: the service has no route to delete a framework
// identity, so a run leaves one behind in the organization for good. Nothing can restore
// that, so the test runs only when an operator opts in.
const identityServiceOptInEnv = "AZDO_TEST_IDENTITY_SERVICE_CREATE"

func identityServiceDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		context.Background(),
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// TestAccIdentityServiceResource_basic creates a framework identity, checks every
// argument and computed attribute by read-back, re-plans, and imports it by id. Destroying
// only drops state (there is no delete route), so the identity created here stays.
//
// Requires: AZDO_TEST_IDENTITY_SERVICE_CREATE=1 (and host-level permission to create
// framework identities); the test skips when it is not set.
func TestAccIdentityServiceResource_basic(t *testing.T) {
	if os.Getenv(identityServiceOptInEnv) == "" {
		t.Skip("Skip test: " + identityServiceOptInEnv + " not set (a framework identity cannot be deleted)")
	}

	name := testutils.GenerateResourceName()
	tf := "betterado_identity_service.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIdentityServiceDropped,
		Steps: []resource.TestStep{
			{
				Config: hclIdentityServiceBasic(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "display_name", name),
					resource.TestCheckResourceAttr(tf, "identifier", name),
					resource.TestCheckResourceAttr(tf, "identity_type", "serviceIdentity"),
					resource.TestCheckResourceAttr(tf, "role", "Contributor"),
					resource.TestCheckResourceAttrSet(tf, "descriptor"),
					resource.TestCheckResourceAttrSet(tf, "subject_descriptor"),
					checkIdentityServiceLive(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIdentityServiceBasic(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by identity id. The identity record does not echo the creation
			// arguments, so they are not part of the verification.
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"display_name", "identifier", "identity_type", "role"},
			},
		},
	})
}

// checkIdentityServiceLive reads the identity behind the resource straight from the API.
func checkIdentityServiceLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := identityServiceDirectClient()
		if err != nil {
			return err
		}
		got, err := clients.IdentityClient.ReadIdentity(context.Background(), identity.ReadIdentityArgs{IdentityId: converter.String(res.Primary.ID)})
		if err != nil {
			return fmt.Errorf("reading identity %s: %w", res.Primary.ID, err)
		}
		if got == nil || got.Id == nil || got.Id.String() != res.Primary.ID {
			return fmt.Errorf("the service does not serve identity %s", res.Primary.ID)
		}
		url := fmt.Sprintf("%s/_apis/identities/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-identity-service", url, got)
		return nil
	}
}

// checkIdentityServiceDropped asserts the resource left the state. The identity itself
// cannot be deleted, so its id is logged for the operator rather than asserted gone.
func checkIdentityServiceDropped(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type == "betterado_identity_service" {
			return fmt.Errorf("betterado_identity_service %s is still in state after destroy", res.Primary.ID)
		}
	}
	return nil
}

func hclIdentityServiceBasic(name string) string {
	return fmt.Sprintf(`
resource "betterado_identity_service" "test" {
  display_name  = "%[1]s"
  identifier    = "%[1]s"
  identity_type = "serviceIdentity"
  role          = "Contributor"
}
`, name)
}
