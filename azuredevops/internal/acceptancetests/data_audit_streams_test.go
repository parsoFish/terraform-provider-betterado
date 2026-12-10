//go:build (all || data_audit_streams) && !exclude_data_audit_streams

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
)

const auditStreamsListEvidenceLabel = "acceptance-data-audit-streams"

// TestAccDataAuditStreams_list reads the audit streams of the organisation
// through the data source and compares them with what the API returns. The
// test never creates a stream (a stream sends the audit log to an endpoint).
func TestAccDataAuditStreams_list(t *testing.T) {
	node := "data.betterado_audit_streams.all"
	config := `data "betterado_audit_streams" "all" {}`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrSet(node, "streams.#"),
					checkAuditStreamsListMatchesTheAPI(node),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkAuditStreamsListMatchesTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		found, err := clients.OrgSettingsReadsClient.ListAuditStreams(context.Background())
		if err != nil {
			return fmt.Errorf("listing audit streams: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(auditStreamsListEvidenceLabel,
			strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://auditservice.dev.azure.com/", 1)+"/_apis/audit/streams?api-version=7.1-preview.1", found)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if got := attrs["streams.#"]; got != strconv.Itoa(len(found)) {
			return fmt.Errorf("%s lists %s streams, the API returns %d", node, got, len(found))
		}
		if strings.TrimRight(attrs["id"], "/") != strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/") {
			return fmt.Errorf("%s has id %q, want the organisation URL", node, attrs["id"])
		}
		sort.SliceStable(found, func(i, j int) bool { return found[i].ID < found[j].ID })
		for i, want := range found {
			prefix := fmt.Sprintf("streams.%d.", i)
			for name, value := range map[string]string{
				"stream_id":     strconv.Itoa(want.ID),
				"consumer_type": want.ConsumerType,
				"display_name":  want.DisplayName,
				"status":        want.Status,
			} {
				if attrs[prefix+name] != value {
					return fmt.Errorf("%s %s%s is %q, the API returns %q", node, prefix, name, attrs[prefix+name], value)
				}
			}
		}
		return nil
	}
}
