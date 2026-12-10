//go:build (all || data_workitemtrackingprocess_workitemtype_behaviors) && !exclude_data_workitemtrackingprocess_workitemtype_behaviors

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

// The Agile user story belongs to the requirements backlog and is its default type.
func TestAccWorkitemtrackingprocessWorkItemTypeBehaviors_DataSource_System(t *testing.T) {
	tfNode := "data.betterado_workitemtrackingprocess_workitemtype_behaviors.test"
	config := fmt.Sprintf(`
data "betterado_workitemtrackingprocess_workitemtype_behaviors" "test" {
  process_id        = "%s"
  work_item_type_id = "Microsoft.VSTS.WorkItemTypes.UserStory"
}
`, agileSystemProcessTypeId)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "id", agileSystemProcessTypeId+"/Microsoft.VSTS.WorkItemTypes.UserStory"),
					resource.TestCheckResourceAttr(tfNode, "behaviors.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "behaviors.0.behavior_id", "System.RequirementBacklogBehavior"),
					resource.TestCheckResourceAttr(tfNode, "behaviors.0.is_default", "true"),
					resource.TestCheckResourceAttr(tfNode, "behaviors.0.is_legacy_default", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "behaviors.0.behavior_url"),
					resource.TestCheckResourceAttrSet(tfNode, "behaviors.0.url"),
					captureWorkItemTypeBehaviorsDataSourceEvidence(tfNode),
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

// A work item type of a custom process reads back what the service holds for it.
func TestAccWorkitemtrackingprocessWorkItemTypeBehaviors_DataSource_Custom(t *testing.T) {
	workItemTypeName := testutils.GenerateWorkItemTypeName()
	processName := testutils.GenerateResourceName()
	tfNode := "data.betterado_workitemtrackingprocess_workitemtype_behaviors.test"
	config := fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = "%s"
  parent_process_type_id = "%s"
}

resource "betterado_workitemtrackingprocess_workitemtype" "test" {
  name       = "%s"
  process_id = betterado_workitemtrackingprocess_process.test.id
}

data "betterado_workitemtrackingprocess_workitemtype_behaviors" "test" {
  process_id        = betterado_workitemtrackingprocess_process.test.id
  work_item_type_id = betterado_workitemtrackingprocess_workitemtype.test.reference_name
}
`, processName, agileSystemProcessTypeId, workItemTypeName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy: func(s *terraform.State) error {
			return testutils.EventuallyGone(func() error { return testutils.CheckProcessDestroyed(s) })
		},
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "process_id", "betterado_workitemtrackingprocess_process.test", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					checkWorkItemTypeBehaviorsMatchAPI(tfNode),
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

func TestAccWorkitemtrackingprocessWorkItemTypeBehaviors_DataSource_UnknownWorkItemType(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_workitemtrackingprocess_workitemtype_behaviors" "test" {
  process_id        = "%s"
  work_item_type_id = "Custom.DoesNotExist"
}
`, agileSystemProcessTypeId),
				ExpectError: regexp.MustCompile(`Not found|Read error`),
			},
		},
	})
}

func getWorkItemTypeBehaviorsFromAPI(tfNode string, s *terraform.State) (*[]workitemtrackingprocess.WorkItemTypeBehavior, string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", fmt.Errorf("%s not found in state", tfNode)
	}
	processID := res.Primary.Attributes["process_id"]
	witRefName := res.Primary.Attributes["work_item_type_id"]
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	agg, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), orgURL)
	if err != nil {
		return nil, "", err
	}
	apiResponse, err := agg.WorkItemTrackingProcessClient.GetBehaviorsForWorkItemType(context.Background(), workitemtrackingprocess.GetBehaviorsForWorkItemTypeArgs{
		ProcessId:              converter.UUID(processID),
		WitRefNameForBehaviors: converter.String(witRefName),
	})
	if err != nil {
		return nil, "", err
	}
	url := fmt.Sprintf("%s/_apis/work/processes/%s/workItemTypesBehaviors/%s/behaviors?api-version=7.1-preview.1", strings.TrimRight(orgURL, "/"), processID, witRefName)
	return apiResponse, url, nil
}

// checkWorkItemTypeBehaviorsMatchAPI asserts the data source lists exactly the behaviors the API returns.
func checkWorkItemTypeBehaviorsMatchAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		apiResponse, _, err := getWorkItemTypeBehaviorsFromAPI(tfNode, s)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[tfNode].Primary.Attributes
		want := 0
		if apiResponse != nil {
			want = len(*apiResponse)
		}
		if got := attrs["behaviors.#"]; got != fmt.Sprint(want) {
			return fmt.Errorf("%s behaviors.# = %q, the API returns %d", tfNode, got, want)
		}
		for i := 0; i < want; i++ {
			b := (*apiResponse)[i]
			if b.Behavior == nil || b.Behavior.Id == nil {
				continue
			}
			if got := attrs[fmt.Sprintf("behaviors.%d.behavior_id", i)]; got != *b.Behavior.Id {
				return fmt.Errorf("%s behaviors.%d.behavior_id = %q, the API returns %q", tfNode, i, got, *b.Behavior.Id)
			}
		}
		return nil
	}
}

// captureWorkItemTypeBehaviorsDataSourceEvidence records the behaviors the API returns.
func captureWorkItemTypeBehaviorsDataSourceEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		apiResponse, url, err := getWorkItemTypeBehaviorsFromAPI(tfNode, s)
		if err != nil {
			return err
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitemtrackingprocess-workitemtype-behaviors", url, apiResponse)
		return nil
	}
}
