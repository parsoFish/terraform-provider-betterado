//go:build (all || data_audit_stream) && !exclude_data_audit_stream

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccAuditStreamDataSource_notFound reads a stream id that no stream has.
// It writes nothing: it checks, against the live service, that the data source
// reaches the audit service and reports the service's "stream cannot be found"
// as a clear error. The data source returning a found stream is covered by
// TestAccAuditStream_complete, which needs the write opt-in.
func TestAccAuditStreamDataSource_notFound(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_audit_stream" "missing" {
  stream_id = 2147480000
}
`,
				ExpectError: regexp.MustCompile(`Audit stream not found`),
			},
		},
	})
}
