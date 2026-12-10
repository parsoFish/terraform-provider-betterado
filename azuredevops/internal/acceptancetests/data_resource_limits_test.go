//go:build (all || data_resource_limits) && !exclude_data_resource_limits

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const hclResourceLimitsDataSource = `
data "betterado_resource_limits" "test" {}
`

// TestAccResourceLimitsDataSource_basic reads the parallelism limits of the
// organisation and compares them with what the service reports.
func TestAccResourceLimitsDataSource_basic(t *testing.T) {
	tfNode := "data.betterado_resource_limits.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclResourceLimitsDataSource,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", "resource-limits"),
					checkResourceLimitsMatchTheService(tfNode),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclResourceLimitsDataSource,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkResourceLimitsMatchTheService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s is not in the state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		limits, err := clients.TaskAgentOrgExtrasClient.GetResourceLimits(context.Background())
		if err != nil {
			return fmt.Errorf("reading the resource limits: %w", err)
		}
		if len(limits) == 0 {
			return fmt.Errorf("the service reports no resource limits")
		}
		if got, want := res.Primary.Attributes["limits.#"], fmt.Sprint(len(limits)); got != want {
			return fmt.Errorf("limits.# is %s, the service reports %s", got, want)
		}
		for i, limit := range limits {
			prefix := fmt.Sprintf("limits.%d.", i)
			if limit.ParallelismTag == nil || res.Primary.Attributes[prefix+"parallelism_tag"] != *limit.ParallelismTag {
				return fmt.Errorf("%sparallelism_tag does not match the service", prefix)
			}
			if limit.TotalCount != nil && res.Primary.Attributes[prefix+"total_count"] != fmt.Sprint(*limit.TotalCount) {
				return fmt.Errorf("%stotal_count is %s, the service reports %d", prefix, res.Primary.Attributes[prefix+"total_count"], *limit.TotalCount)
			}
			if limit.QuotaID != nil && res.Primary.Attributes[prefix+"quota_id"] != limit.QuotaID.String() {
				return fmt.Errorf("%squota_id does not match the service", prefix)
			}
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-resource-limits", orgURL+"/_apis/distributedtask/resourcelimits?api-version=7.1-preview.1", limits)
		return nil
	}
}
