//go:build (all || data_extension_audit_log) && !exclude_data_extension_audit_log

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

// TestAccExtensionAuditLogDataSource_basic reads the audit log of an extension
// the organisation already has installed and compares it with the API.
func TestAccExtensionAuditLogDataSource_basic(t *testing.T) {
	host := extensionMgmtFindHost(t, true)
	ds := "data.betterado_extension_audit_log.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_extension_audit_log" "test" {
  publisher_name = %[1]q
  extension_name = %[2]q
}
`, host.Publisher, host.Extension),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(ds, "id", host.Publisher+"/"+host.Extension),
					func(s *terraform.State) error {
						clients, err := extensionMgmtDirectClient()
						if err != nil {
							return err
						}
						log, err := clients.ExtensionMgmtDataClient.GetAuditLog(context.Background(), &extensionmgmtdata.ExtensionArgs{PublisherName: &host.Publisher, ExtensionName: &host.Extension})
						if err != nil {
							return err
						}
						want := 0
						if log.Entries != nil {
							want = len(*log.Entries)
						}
						_ = testutils.CaptureLiveEvidence("acceptance-data-extension-audit-log", extensionMgmtURL("AuditLog/"+host.Publisher+"/"+host.Extension), log)
						if want == 0 {
							return fmt.Errorf("extension %s/%s has no audit entries to compare with", host.Publisher, host.Extension)
						}
						return resource.TestCheckResourceAttr(ds, "entries.#", strconv.Itoa(want))(s)
					},
					resource.TestCheckResourceAttrSet(ds, "entries.0.audit_action"),
					resource.TestCheckResourceAttrSet(ds, "entries.0.audit_date"),
				),
			},
		},
	})
}
