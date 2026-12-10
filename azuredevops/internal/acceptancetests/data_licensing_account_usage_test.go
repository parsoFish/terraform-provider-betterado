//go:build (all || data_licensing_account_usage) && !exclude_data_licensing_account_usage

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

// TestAccLicensingAccountUsageDataSource_Basic reads the licence usage of the
// organisation and checks every row's licence and source against the service.
func TestAccLicensingAccountUsageDataSource_Basic(t *testing.T) {
	tf := "data.betterado_licensing_account_usage.usage"
	const config = `data "betterado_licensing_account_usage" "usage" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", "licensing_account_usage"),
					resource.TestCheckResourceAttrSet(tf, "usage.0.license_code"),
					resource.TestCheckResourceAttrSet(tf, "usage.0.licensing_source"),
					resource.TestCheckResourceAttrSet(tf, "usage.0.provisioned_count"),
					resource.TestCheckResourceAttrSet(tf, "usage.0.used_count"),
					resource.TestCheckResourceAttrSet(tf, "usage.0.msdn_expired_count"),
					resource.TestCheckResourceAttrSet(tf, "usage.0.disabled_count"),
					resource.TestCheckResourceAttrSet(tf, "usage.0.pending_provisioned_count"),
					checkLicensingAccountUsageAgainstService(tf),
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

// checkLicensingAccountUsageAgainstService compares the licence code, the name the
// provider gives it and the source of every row with the service's own answer.
// Counts move with the organisation, so only their presence is asserted above.
func checkLicensingAccountUsageAgainstService(tf string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the Azure DevOps client: %w", err)
		}
		rows, err := clients.LicensingClient.GetAccountLicensesUsage(context.Background(), licensing.GetAccountLicensesUsageArgs{})
		if err != nil {
			return fmt.Errorf("reading the licence usage: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-licensing-account-usage", licensingAccServiceURL("vssps", "_apis/licensing/usage"), rows)
		if rows == nil || len(*rows) == 0 {
			return fmt.Errorf("the service returned no usage rows")
		}
		count, err := licensingAccStateAttr(s, tf, "usage.#")
		if err != nil {
			return err
		}
		if count != strconv.Itoa(len(*rows)) {
			return fmt.Errorf("usage.# = %s, the service returned %d rows", count, len(*rows))
		}
		names := map[int]string{0: "none", 1: "earlyAdopter", 2: "express", 3: "professional", 4: "advanced", 5: "stakeholder"}
		for i, row := range *rows {
			if row.License == nil || row.License.License == nil || row.License.Source == nil {
				return fmt.Errorf("row %d carries no licence", i)
			}
			want := map[string]string{
				fmt.Sprintf("usage.%d.license_code", i):      strconv.Itoa(*row.License.License),
				fmt.Sprintf("usage.%d.licensing_source", i):  string(*row.License.Source),
				fmt.Sprintf("usage.%d.provisioned_count", i): strconv.Itoa(*row.ProvisionedCount),
			}
			if name, ok := names[*row.License.License]; ok {
				want[fmt.Sprintf("usage.%d.license_type", i)] = name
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
		}
		return nil
	}
}
