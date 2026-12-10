//go:build (all || data_users_summary) && !exclude_data_users_summary

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// dataUsersSummaryCheckAgainstAPI asserts the data source holds the licence
// counts the service reports for the same select.
func dataUsersSummaryCheckAgainstAPI(dsNode string, selectParts *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[dsNode]
		if !ok {
			return fmt.Errorf("%s not found in state", dsNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("creating client: %w", err)
		}
		summary, err := clients.EntitlementReadsClient.GetUsersSummary(context.Background(), entitlementreads.GetUsersSummaryArgs{Select: selectParts})
		if err != nil {
			return fmt.Errorf("reading the users summary: %w", err)
		}
		url := fmt.Sprintf("%s/_apis/userentitlementsummary", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"))
		_ = testutils.CaptureLiveEvidence("acceptance-data-users-summary", url, summary)

		if summary.Licenses == nil || len(*summary.Licenses) == 0 {
			return fmt.Errorf("the organisation reports no licences to compare with")
		}
		got, err := strconv.Atoi(res.Primary.Attributes["licenses.#"])
		if err != nil {
			return fmt.Errorf("reading licenses.#: %w", err)
		}
		if got != len(*summary.Licenses) {
			return fmt.Errorf("licenses.# = %d, the service reports %d", got, len(*summary.Licenses))
		}
		first := (*summary.Licenses)[0]
		for attribute, want := range map[string]string{
			"licenses.0.license_name": converter.ToString(first.LicenseName, ""),
			"licenses.0.source":       converter.ToString(first.Source, ""),
			"licenses.0.assigned":     strconv.Itoa(converter.ToInt(first.Assigned, 0)),
			"licenses.0.total":        strconv.Itoa(converter.ToInt(first.Total, 0)),
		} {
			if res.Primary.Attributes[attribute] != want {
				return fmt.Errorf("%s = %q, the service reports %q", attribute, res.Primary.Attributes[attribute], want)
			}
		}
		return nil
	}
}

func TestAccDataUsersSummary_basic(t *testing.T) {
	ds := "data.betterado_users_summary.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataUsersSummary(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "users-summary"),
					resource.TestCheckResourceAttrSet(ds, "licenses.0.license_name"),
					resource.TestCheckResourceAttrSet(ds, "licenses.0.total"),
					resource.TestCheckResourceAttrSet(ds, "default_access_level.license_display_name"),
					resource.TestCheckResourceAttrSet(ds, "available_access_levels.0.license_display_name"),
					resource.TestCheckResourceAttrSet(ds, "group_options.0.group_display_name"),
					dataUsersSummaryCheckAgainstAPI(ds, nil),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclDataUsersSummary(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// A select is sent to the service and the result still matches it.
			{
				Config: hclDataUsersSummary(`select = "Licenses"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "select", "Licenses"),
					resource.TestCheckResourceAttrSet(ds, "licenses.0.license_name"),
					dataUsersSummaryCheckAgainstAPI(ds, converter.String("Licenses")),
				),
			},
		},
	})
}

func hclDataUsersSummary(extra string) string {
	return fmt.Sprintf(`
data "betterado_users_summary" "test" {
  %s
}
`, extra)
}
