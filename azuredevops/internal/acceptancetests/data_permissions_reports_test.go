//go:build (all || data_permissions_reports) && !exclude_data_permissions_reports

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccPermissionsReportsDataSource_list lists the permissions reports of the
// organisation. A bare organisation has none, so the list may be empty; the
// test asserts the call succeeds, that the data source agrees with the live API
// on how many reports there are, and that a status filter is accepted. Reading
// one report by id needs a report, which only the (excluded) create job request
// makes: that path is covered by unit tests.
func TestAccPermissionsReportsDataSource_list(t *testing.T) {
	ds := "data.betterado_permissions_reports.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_permissions_reports" "test" {}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", "permissions-reports"),
					resource.TestCheckResourceAttrSet(ds, "reports.#"),
					checkPermissionsReportsMatchLive(ds),
				),
			},
			{
				Config: `
data "betterado_permissions_reports" "test" {
  status = "completedSuccessfully"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(ds, "reports.#"),
					resource.TestCheckResourceAttr(ds, "status", "completedSuccessfully"),
				),
			},
		},
	})
}

// checkPermissionsReportsMatchLive compares the data source's report count with
// a live list call and records the response as live evidence.
func checkPermissionsReportsMatchLive(ds string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[ds]
		if !ok {
			return fmt.Errorf("data source %s not found in state", ds)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		reports, err := clients.PermissionsReportClient.ListPermissionsReports(context.Background())
		if err != nil {
			return fmt.Errorf("listing permissions reports live: %w", err)
		}
		if want := fmt.Sprint(len(reports)); res.Primary.Attributes["reports.#"] != want {
			return fmt.Errorf("data source reports.# is %s, live list has %s", res.Primary.Attributes["reports.#"], want)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-permissions-reports", "_apis/PermissionsReport?api-version=7.1-preview.1", reports)
		return nil
	}
}
