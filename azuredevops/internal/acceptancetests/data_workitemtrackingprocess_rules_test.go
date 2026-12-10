//go:build (all || data_workitemtrackingprocess_rules) && !exclude_data_workitemtrackingprocess_rules

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestAccWorkitemtrackingprocessRules_DataSource_Get(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	ruleNode := "betterado_workitemtrackingprocess_rule.test"
	tfNode := "data.betterado_workitemtrackingprocess_rules.test"
	systemNode := "data.betterado_workitemtrackingprocess_rules.system"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error { return testutils.CheckProcessDestroyed(s) })
		},
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceRules(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "process_id", "betterado_workitemtrackingprocess_process.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					// The rule created by the resource, with the conditions and actions it was configured with.
					checkRulesContainCustom(tfNode, ruleNode),
					// System rules are readable although they cannot be managed.
					checkNestedListHasAtLeast(systemNode, "rules", 1),
					checkNestedListAnyHas(systemNode, "rules", "customization_type", "system"),
					checkNestedListEntry(systemNode, "rules", "conditions.0.condition_type", "whenNotChanged", map[string]string{"is_enabled": "true"}),
					captureRulesDataSourceEvidence(tfNode),
				),
			},
			{
				Config:             hclDataSourceRules(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessRules_DataSource_UnknownWorkItemType(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_rules" "test" {
  process_id        = "%s"
  work_item_type_id = "Custom.DoesNotExist"
}
`, agileSystemProcessTypeId),
				ExpectError: regexpNotFoundOrReadError,
			},
		},
	})
}

func hclDataSourceRules(workItemTypeName, processName string) string {
	return fmt.Sprintf(`
%s

data "betterado_workitemtrackingprocess_rules" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  depends_on        = [betterado_workitemtrackingprocess_rule.test]
}

data "betterado_workitemtrackingprocess_rules" "system" {
  process_id        = "%s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
}
`, ruleWithDisallowValue(workItemTypeName, processName), agileSystemProcessTypeId)
}

func checkRulesContainCustom(tfNode, ruleNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[ruleNode]
		if !ok {
			return fmt.Errorf("%s not found in state", ruleNode)
		}
		return checkNestedListEntry(tfNode, "rules", "id", res.Primary.Attributes["id"], map[string]string{
			"name":                        "Test disallowValue Rule",
			"is_enabled":                  "true",
			"customization_type":          "custom",
			"url":                         res.Primary.Attributes["url"],
			"conditions.#":                "1",
			"conditions.0.condition_type": "whenWas",
			"conditions.0.field":          "System.State",
			"conditions.0.value":          "New",
			"actions.#":                   "1",
			"actions.0.action_type":       "disallowValue",
			"actions.0.target_field":      "System.State",
			"actions.0.value":             "Closed",
		})(s)
	}
}

// captureRulesDataSourceEvidence records the rules the API returns.
func captureRulesDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		processID := res.Primary.Attributes["process_id"]
		witRefName := res.Primary.Attributes["work_item_type_id"]
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		agg, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return err
		}
		apiResponse, err := agg.WorkItemTrackingProcessClient.GetProcessWorkItemTypeRules(context.Background(), workitemtrackingprocess.GetProcessWorkItemTypeRulesArgs{
			ProcessId:  converter.UUID(processID),
			WitRefName: converter.String(witRefName),
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s/rules?api-version=7.1-preview.2", strings.TrimRight(orgURL, "/"), processID, witRefName)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-rules", url, apiResponse)
		return nil
	}
}
