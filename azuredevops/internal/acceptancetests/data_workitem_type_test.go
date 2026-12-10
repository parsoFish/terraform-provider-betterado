//go:build (all || data_workitem_type) && !exclude_data_workitem_type

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclWorkItemTypeDataSource(typeName string) string {
	return witCatalogAccProject() + fmt.Sprintf(`
data "betterado_workitem_type" "test" {
  project_id = data.betterado_project.project.id
  name       = %q
}
`, typeName)
}

func witTypeFromAPI(projectID, typeName string) (*workitemtracking.WorkItemType, error) {
	clients, err := witCatalogAccClient()
	if err != nil {
		return nil, err
	}
	workItemType, err := clients.WorkItemTrackingClient.GetWorkItemType(context.Background(), workitemtracking.GetWorkItemTypeArgs{Project: &projectID, Type: &typeName})
	if err != nil || workItemType == nil {
		return nil, fmt.Errorf("GetWorkItemType(%s, %s): %v", projectID, typeName, err)
	}
	return workItemType, nil
}

func TestAccWorkItemTypeDataSource_read(t *testing.T) {
	const node = "data.betterado_workitem_type.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemTypeDataSource("Task"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(node, "name", "Task"),
					resource.TestCheckResourceAttr(node, "reference_name", "Microsoft.VSTS.WorkItemTypes.Task"),
					resource.TestCheckResourceAttrSet(node, "description"),
					resource.TestCheckResourceAttrSet(node, "color"),
					resource.TestCheckResourceAttr(node, "icon_id", "icon_clipboard"),
					resource.TestCheckResourceAttrSet(node, "icon_url"),
					resource.TestCheckResourceAttr(node, "is_disabled", "false"),
					resource.TestCheckResourceAttrSet(node, "url"),
					witCatalogAccListHas(node, "fields", "reference_name", "System.Title"),
					witCatalogAccListHas(node, "states", "name", "Active"),
					witCatalogAccListHas(node, "states", "category", "InProgress"),
					witCatalogAccListHas(node, "transitions", "from", "New"),
					witCatalogAccListHas(node, "transitions", "to", "Closed"),
					checkWorkItemTypeMatchesAPI(node, "Task"),
					captureWorkItemTypeDataSourceEvidence(node, "Task"),
				),
			},
			// Idempotency: re-planning the same configuration produces no diff.
			{
				Config:   hclWorkItemTypeDataSource("Task"),
				PlanOnly: true,
			},
		},
	})
}

func TestAccWorkItemTypeDataSource_unknownType(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclWorkItemTypeDataSource(testutils.GenerateResourceName()),
				ExpectError: regexp.MustCompile(`reading work item type`),
			},
		},
	})
}

// checkWorkItemTypeMatchesAPI asserts the field, state and transition counts
// equal what the live API returns for the type.
func checkWorkItemTypeMatchesAPI(node, typeName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		workItemType, err := witTypeFromAPI(res.Primary.Attributes["project_id"], typeName)
		if err != nil {
			return err
		}
		transitions := 0
		if workItemType.Transitions != nil {
			for _, list := range *workItemType.Transitions {
				transitions += len(list)
			}
		}
		fields, states, color := 0, 0, ""
		if workItemType.Color != nil {
			color = *workItemType.Color
		}
		if workItemType.Fields != nil {
			fields = len(*workItemType.Fields)
		}
		if workItemType.States != nil {
			states = len(*workItemType.States)
		}
		return resource.ComposeTestCheckFunc(
			witCatalogAccCount(node, "fields", func() (int, error) { return fields, nil }),
			witCatalogAccCount(node, "states", func() (int, error) { return states, nil }),
			witCatalogAccCount(node, "transitions", func() (int, error) { return transitions, nil }),
			resource.TestCheckResourceAttr(node, "color", color),
		)(s)
	}
}

// captureWorkItemTypeDataSourceEvidence persists a live GET of the work item type as demo
// evidence. Best-effort: a failure never fails the test.
func captureWorkItemTypeDataSourceEvidence(node, typeName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		workItemType, err := witTypeFromAPI(projectID, typeName)
		if err != nil {
			return nil //nolint:nilerr
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/workitemtypes/%s?api-version=7.1", witCatalogAccOrgURL(), projectID, typeName)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitem-type", url, workItemType)
		return nil
	}
}
