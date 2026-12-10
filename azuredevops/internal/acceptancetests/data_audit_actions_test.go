//go:build (all || data_audit_actions) && !exclude_data_audit_actions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/audit"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const auditActionsEvidenceLabel = "acceptance-data-audit-actions"

// TestAccDataAuditActions_catalog reads the audit actions catalog of the
// organisation, narrowed to one area and whole, and compares every entry with
// what the API returns. It is a read-only test: nothing is written.
func TestAccDataAuditActions_catalog(t *testing.T) {
	const area = "Git"
	filtered := `data "betterado_audit_actions" "test" { area_name = "` + area + `" }`
	whole := `data "betterado_audit_actions" "test" {}`
	node := "data.betterado_audit_actions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: filtered,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttr(node, "area_name", area),
					resource.TestCheckResourceAttrSet(node, "actions.0.action_id"),
					resource.TestCheckResourceAttr(node, "actions.0.area", area),
					resource.TestCheckResourceAttrSet(node, "actions.0.category"),
					checkAuditActionsMatchTheAPI(node, area),
				),
			},
			{
				Config:             filtered,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: whole,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(node, "area_name"),
					resource.TestCheckResourceAttrSet(node, "actions.0.action_id"),
					checkAuditActionsMatchTheAPI(node, ""),
				),
			},
			{
				Config:      `data "betterado_audit_actions" "test" { area_name = "` + testutils.GenerateResourceName() + `" }`,
				ExpectError: regexp.MustCompile(`(?s)Error reading audit actions.*no Audit actions found`),
			},
		},
	})
}

func checkAuditActionsMatchTheAPI(node, area string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		args := audit.GetActionsArgs{}
		url := strings.Replace(os.Getenv("AZDO_ORG_SERVICE_URL"), "https://dev.azure.com/", "https://auditservice.dev.azure.com/", 1) + "/_apis/audit/actions?api-version=7.1-preview.1"
		if area != "" {
			args.AreaName = &area
			url += "&areaName=" + area
		}
		found, err := clients.AuditActionsClient.GetActions(context.Background(), args)
		if err != nil {
			return fmt.Errorf("listing audit actions: %w", err)
		}
		if found == nil || len(*found) == 0 {
			return fmt.Errorf("the API returned no audit actions")
		}
		_ = testutils.CaptureLiveEvidence(auditActionsEvidenceLabel, url, found)

		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		attrs := res.Primary.Attributes
		if got := attrs["actions.#"]; got != strconv.Itoa(len(*found)) {
			return fmt.Errorf("%s lists %s actions, the API returns %d", node, got, len(*found))
		}
		type facts struct{ area, category string }
		want := map[string]facts{}
		for _, a := range *found {
			if a.ActionId == nil || a.Area == nil || a.Category == nil {
				return fmt.Errorf("the API returned an action with a missing field: %+v", a)
			}
			want[*a.ActionId] = facts{*a.Area, string(*a.Category)}
		}
		for i := 0; i < len(*found); i++ {
			id := attrs[fmt.Sprintf("actions.%d.action_id", i)]
			w, ok := want[id]
			if !ok {
				return fmt.Errorf("%s lists action %q the API does not return", node, id)
			}
			if got := attrs[fmt.Sprintf("actions.%d.area", i)]; got != w.area {
				return fmt.Errorf("%s action %q has area %q, the API says %q", node, id, got, w.area)
			}
			if got := attrs[fmt.Sprintf("actions.%d.category", i)]; got != w.category {
				return fmt.Errorf("%s action %q has category %q, the API says %q", node, id, got, w.category)
			}
			delete(want, id)
		}
		if len(want) != 0 {
			return fmt.Errorf("%s is missing %d actions the API returns", node, len(want))
		}
		return nil
	}
}
