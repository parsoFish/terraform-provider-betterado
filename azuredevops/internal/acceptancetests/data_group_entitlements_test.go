//go:build (all || data_group_entitlements) && !exclude_data_group_entitlements

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccGroupEntitlementsDataSource_Basic lists every group entitlement of the
// organisation and checks the first listed against the service.
func TestAccGroupEntitlementsDataSource_Basic(t *testing.T) {
	tf := "data.betterado_group_entitlements.all"
	const config = `data "betterado_group_entitlements" "all" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", "group_entitlements"),
					resource.TestCheckResourceAttrSet(tf, "entitlements.#"),
					checkGroupEntitlementsAgainstService(tf),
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

// checkGroupEntitlementsAgainstService finds the first listed entitlement in the
// service's own list and compares what the data source read.
func checkGroupEntitlementsAgainstService(tf string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		count, err := licensingAccStateAttr(s, tf, "entitlements.#")
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(count)
		if err != nil {
			return fmt.Errorf("entitlements.# is %q: %w", count, err)
		}
		all, err := licensingAccGroupEntitlements()
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-group-entitlements", licensingAccServiceURL("vsaex", "_apis/groupentitlements"), all)
		if n == 0 {
			if len(all) != 0 {
				return fmt.Errorf("the data source listed no group entitlement, the service lists %d", len(all))
			}
			return nil
		}
		id, err := licensingAccStateAttr(s, tf, "entitlements.0.id")
		if err != nil {
			return err
		}
		for _, ge := range all {
			if ge.Id == nil || ge.Id.String() != id {
				continue
			}
			want := map[string]string{}
			if ge.Group != nil && ge.Group.DisplayName != nil {
				want["entitlements.0.display_name"] = *ge.Group.DisplayName
			}
			if ge.Group != nil && ge.Group.Descriptor != nil {
				want["entitlements.0.descriptor"] = *ge.Group.Descriptor
			}
			if ge.LicenseRule != nil && ge.LicenseRule.AccountLicenseType != nil {
				want["entitlements.0.account_license_type"] = string(*ge.LicenseRule.AccountLicenseType)
			}
			if ge.Status != nil {
				want["entitlements.0.status"] = string(*ge.Status)
			}
			for key, expected := range want {
				got, err := licensingAccStateAttr(s, tf, key)
				if err != nil {
					return err
				}
				if got != expected {
					return fmt.Errorf("%s = %q, the service says %q", key, got, expected)
				}
			}
			return nil
		}
		return fmt.Errorf("the entitlement %s the data source listed is not in the service's list", id)
	}
}
