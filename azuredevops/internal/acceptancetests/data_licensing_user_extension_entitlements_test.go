//go:build (all || data_licensing_user_extension_entitlements) && !exclude_data_licensing_user_extension_entitlements

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// dataLicensingUserExtensionEntitlementsCheckAgainstAPI asserts the data source
// lists the extensions the service reports for the user it was given.
func dataLicensingUserExtensionEntitlementsCheckAgainstAPI(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dsNode)
		}
		userID, err := uuid.Parse(res.Primary.Attributes["user_id"])
		if err != nil {
			return fmt.Errorf("user_id %q is not a UUID: %w", res.Primary.Attributes["user_id"], err)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("creating client: %w", err)
		}
		extensions, err := clients.EntitlementReadsClient.GetExtensionsAssignedToUser(context.Background(), entitlementreads.GetExtensionsAssignedToUserArgs{UserId: &userID})
		if err != nil {
			return fmt.Errorf("reading the extensions of the user: %w", err)
		}
		url := fmt.Sprintf("%s/_apis/licensing/extensionentitlements/%s", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), userID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-licensing-user-extension-entitlements", url, extensions)

		got, err := strconv.Atoi(res.Primary.Attributes["extensions.#"])
		if err != nil {
			return fmt.Errorf("reading extensions.#: %w", err)
		}
		if got != len(extensions) {
			return fmt.Errorf("extensions.# = %d, the service reports %d", got, len(extensions))
		}
		for i, extension := range extensions {
			if res.Primary.Attributes[fmt.Sprintf("extensions.%d.extension_id", i)] != extension.ExtensionID {
				return fmt.Errorf("extensions.%d.extension_id = %q, the service reports %q", i, res.Primary.Attributes[fmt.Sprintf("extensions.%d.extension_id", i)], extension.ExtensionID)
			}
		}
		return nil
	}
}

func TestAccDataLicensingUserExtensionEntitlements_basic(t *testing.T) {
	ds := "data.betterado_licensing_user_extension_entitlements.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataLicensingUserExtensionEntitlements(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(ds, "id", "data.betterado_user_entitlements.users", "entitlements.0.id"),
					resource.TestCheckResourceAttrPair(ds, "user_id", "data.betterado_user_entitlements.users", "entitlements.0.id"),
					resource.TestCheckResourceAttrSet(ds, "extensions.#"),
					dataLicensingUserExtensionEntitlementsCheckAgainstAPI(ds),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataLicensingUserExtensionEntitlements(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclDataLicensingUserExtensionEntitlements reads the extensions of the first
// user the organisation lists.
func hclDataLicensingUserExtensionEntitlements() string {
	return `
data "betterado_user_entitlements" "users" {}

data "betterado_licensing_user_extension_entitlements" "test" {
  user_id = data.betterado_user_entitlements.users.entitlements[0].id
}
`
}
