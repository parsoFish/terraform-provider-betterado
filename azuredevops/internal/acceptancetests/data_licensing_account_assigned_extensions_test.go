//go:build (all || data_licensing_account_assigned_extensions) && !exclude_data_licensing_account_assigned_extensions

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccLicensingAccountAssignedExtensionsDataSource_Basic reads the extensions
// assigned in the organisation. A bare organisation has none, so the list is
// compared with the service's own, element by element when it is not empty.
func TestAccLicensingAccountAssignedExtensionsDataSource_Basic(t *testing.T) {
	tf := "data.betterado_licensing_account_assigned_extensions.assigned"
	const config = `data "betterado_licensing_account_assigned_extensions" "assigned" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", "licensing_account_assigned_extensions"),
					resource.TestCheckResourceAttrSet(tf, "extensions.#"),
					checkLicensingAssignedExtensionsAgainstService(tf),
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

func checkLicensingAssignedExtensionsAgainstService(tf string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the Azure DevOps client: %w", err)
		}
		found, err := clients.LicensingClient.GetAccountAssignedExtensions(context.Background(), licensing.GetAccountAssignedExtensionsArgs{})
		if err != nil {
			return fmt.Errorf("reading the assigned extensions: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-licensing-account-assigned-extensions", licensingAccServiceURL("vssps", "_apis/licensing/accountassignedextensions"), found)
		if found == nil {
			return fmt.Errorf("the service returned no list")
		}
		count, err := licensingAccStateAttr(s, tf, "extensions.#")
		if err != nil {
			return err
		}
		if count != strconv.Itoa(len(*found)) {
			return fmt.Errorf("extensions.# = %s, the service returned %d", count, len(*found))
		}
		for i, e := range *found {
			if e.ExtensionGalleryId == nil {
				continue
			}
			got, err := licensingAccStateAttr(s, tf, fmt.Sprintf("extensions.%d.extension_id", i))
			if err != nil {
				return err
			}
			if got != *e.ExtensionGalleryId {
				return fmt.Errorf("extensions.%d.extension_id = %q, the service says %q", i, got, *e.ExtensionGalleryId)
			}
		}
		return nil
	}
}
