//go:build (all || data_licensing_extension_status) && !exclude_data_licensing_extension_status

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// dataLicensingExtensionStatusExtension is a built-in extension every organisation lists.
const dataLicensingExtensionStatusExtension = "ms.feed"

// dataLicensingExtensionStatusCheckAgainstAPI asserts the data source lists
// exactly the users the service reports the extension's status for, sorted by
// user id, and that every status round-trips.
func dataLicensingExtensionStatusCheckAgainstAPI(dsNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dsNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("creating client: %w", err)
		}
		extensionID := dataLicensingExtensionStatusExtension
		users, err := clients.EntitlementReadsClient.GetExtensionStatusForUsers(context.Background(), entitlementreads.GetExtensionStatusForUsersArgs{ExtensionId: &extensionID})
		if err != nil {
			return fmt.Errorf("reading the extension status: %w", err)
		}
		url := fmt.Sprintf("%s/_apis/licensing/extensionentitlements/all/%s", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), extensionID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-licensing-extension-status", url, users)
		if len(users) == 0 {
			return fmt.Errorf("the service reports the status of %s for no user", extensionID)
		}

		got, err := strconv.Atoi(res.Primary.Attributes["users.#"])
		if err != nil {
			return fmt.Errorf("reading users.#: %w", err)
		}
		if got != len(users) {
			return fmt.Errorf("users.# = %d, the service reports %d", got, len(users))
		}
		ids := make([]string, 0, len(users))
		for id := range users {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for i, id := range ids {
			prefix := fmt.Sprintf("users.%d.", i)
			for attribute, want := range map[string]string{
				"user_id":           id,
				"assignment_status": converter.ToString(users[id].AssignmentStatus, ""),
			} {
				if res.Primary.Attributes[prefix+attribute] != want {
					return fmt.Errorf("%s%s = %q, the service reports %q", prefix, attribute, res.Primary.Attributes[prefix+attribute], want)
				}
			}
		}
		return nil
	}
}

func TestAccDataLicensingExtensionStatus_basic(t *testing.T) {
	ds := "data.betterado_licensing_extension_status.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataLicensingExtensionStatus(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", dataLicensingExtensionStatusExtension),
					resource.TestCheckResourceAttr(ds, "extension_id", dataLicensingExtensionStatusExtension),
					resource.TestCheckResourceAttrSet(ds, "users.0.user_id"),
					resource.TestCheckResourceAttrSet(ds, "users.0.assignment_status"),
					dataLicensingExtensionStatusCheckAgainstAPI(ds),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataLicensingExtensionStatus(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataLicensingExtensionStatus() string {
	return fmt.Sprintf(`
data "betterado_licensing_extension_status" "test" {
  extension_id = %q
}
`, dataLicensingExtensionStatusExtension)
}
