//go:build (all || data_workitemtrackingprocess_rule) && !exclude_data_workitemtrackingprocess_rule

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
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

func TestAccWorkitemtrackingprocessRule_DataSource_Get(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	ruleNode := "betterado_workitemtrackingprocess_rule.test"
	tfNode := "data.betterado_workitemtrackingprocess_rule.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             ruleCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceRule(workItemTypeName, processName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", ruleNode, "id"),
					resource.TestCheckResourceAttrPair(tfNode, "process_id", "betterado_workitemtrackingprocess_process.test", "id"),
					resource.TestCheckResourceAttrPair(tfNode, "url", ruleNode, "url"),
					resource.TestCheckResourceAttr(tfNode, "name", "Test disallowValue Rule"),
					resource.TestCheckResourceAttr(tfNode, "is_enabled", "true"),
					resource.TestCheckResourceAttr(tfNode, "customization_type", "custom"),
					resource.TestCheckResourceAttrPair(tfNode, "customization_type", ruleNode, "customization_type"),
					resource.TestCheckResourceAttr(tfNode, "conditions.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "conditions.0.condition_type", "whenWas"),
					resource.TestCheckResourceAttr(tfNode, "conditions.0.field", "System.State"),
					resource.TestCheckResourceAttr(tfNode, "conditions.0.value", "New"),
					resource.TestCheckResourceAttr(tfNode, "actions.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "actions.0.action_type", "disallowValue"),
					resource.TestCheckResourceAttr(tfNode, "actions.0.target_field", "System.State"),
					resource.TestCheckResourceAttr(tfNode, "actions.0.value", "Closed"),
					captureRuleDataSourceEvidence(tfNode),
				),
			},
			{
				Config:             hclDataSourceRule(workItemTypeName, processName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// A system rule has no name and cannot be managed, but it can be read.
func TestAccWorkitemtrackingprocessRule_DataSource_SystemRule(t *testing.T) {
	tfNode := "data.betterado_workitemtrackingprocess_rule.system"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_rules" "system" {
  process_id        = "%[1]s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
}

data "betterado_workitemtrackingprocess_rule" "system" {
  process_id        = "%[1]s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
  id                = data.betterado_workitemtrackingprocess_rules.system.rules[0].id
}
`, agileSystemProcessTypeId),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "id", "data.betterado_workitemtrackingprocess_rules.system", "rules.0.id"),
					resource.TestCheckResourceAttrPair(tfNode, "customization_type", "data.betterado_workitemtrackingprocess_rules.system", "rules.0.customization_type"),
					resource.TestCheckResourceAttr(tfNode, "customization_type", "system"),
					resource.TestCheckResourceAttrSet(tfNode, "url"),
					resource.TestCheckResourceAttrSet(tfNode, "actions.#"),
				),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessRule_DataSource_UnknownRule(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_rule" "test" {
  process_id        = "%s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.Bug"
  id                = "00000000-0000-4000-8000-000000000001"
}
`, agileSystemProcessTypeId),
				ExpectError: regexp.MustCompile(`Not found|Read error`),
			},
		},
	})
}

func hclDataSourceRule(workItemTypeName, processName string) string {
	return fmt.Sprintf(`
%s

data "betterado_workitemtrackingprocess_rule" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
  id                = betterado_workitemtrackingprocess_rule.test.id
}
`, ruleWithDisallowValue(workItemTypeName, processName))
}

// captureRuleDataSourceEvidence records the rule the API returns.
func captureRuleDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		processID := res.Primary.Attributes["process_id"]
		witRefName := res.Primary.Attributes["work_item_type_id"]
		ruleID := res.Primary.Attributes["id"]
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		agg, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
		if err != nil {
			return err
		}
		apiResponse, err := agg.WorkItemTrackingProcessClient.GetProcessWorkItemTypeRule(context.Background(), workitemtrackingprocess.GetProcessWorkItemTypeRuleArgs{
			ProcessId:  converter.UUID(processID),
			WitRefName: converter.String(witRefName),
			RuleId:     converter.UUID(ruleID),
		})
		if err != nil {
			return err
		}
		url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypes/%s/rules/%s?api-version=7.1-preview.2", strings.TrimRight(orgURL, "/"), processID, witRefName, ruleID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-rule", url, apiResponse)
		return nil
	}
}
