//go:build (all || data_workitem_tags) && !exclude_data_workitem_tags

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// hclWorkItemTagsDataSource tags a work item with tag, then reads the project's
// tags after it exists.
func hclWorkItemTagsDataSource(title, tag string) string {
	return witCatalogAccProject() + fmt.Sprintf(`
resource "betterado_workitem" "tagged" {
  project_id = data.betterado_project.project.id
  type       = "Issue"
  title      = %[1]q
  tags       = [%[2]q]
}

data "betterado_workitem_tags" "project" {
  project_id = data.betterado_project.project.id
  depends_on = [betterado_workitem.tagged]
}
`, title, tag)
}

func TestAccWorkItemTagsDataSource_read(t *testing.T) {
	title := testutils.GenerateResourceName()
	tag := testutils.GenerateResourceName()
	node := "data.betterado_workitem_tags.project"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWorkItemTagsFixtureDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemTagsDataSource(title, tag),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					witCatalogAccListHas(node, "tags", "name", tag),
					checkWorkItemTagsMatchAPI(node, tag),
					captureWorkItemTagsEvidence(node),
				),
			},
			// Idempotency: re-planning the same configuration produces no diff.
			{
				Config:   hclWorkItemTagsDataSource(title, tag),
				PlanOnly: true,
			},
		},
	})
}

// checkWorkItemTagsFixtureDestroyed asserts the work item the test created is
// gone (soft-deleted: it no longer resolves as an active work item).
func checkWorkItemTagsFixtureDestroyed(s *terraform.State) error {
	clients, err := witCatalogAccClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitem" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("invalid work item ID %q: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.WorkItemTrackingClient.GetWorkItem(context.Background(), workitemtracking.GetWorkItemArgs{Project: &projectID, Id: &id})
			if err == nil {
				return fmt.Errorf("work item %d still exists after destroy", id)
			}
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return fmt.Errorf("reading work item %d after destroy: %w", id, err)
		}); err != nil {
			return err
		}
	}
	return nil
}

func witTagsListFromAPI(clients *client.AggregatedClient, projectID string) (*[]workitemtracking.WorkItemTagDefinition, error) {
	tags, err := clients.WorkItemTrackingClient.GetTags(context.Background(), workitemtracking.GetTagsArgs{Project: &projectID})
	if err != nil || tags == nil {
		return nil, fmt.Errorf("GetTags(%s): %v", projectID, err)
	}
	return tags, nil
}

// checkWorkItemTagsMatchAPI asserts the tag created by the test carries the
// same id and name the live API reports for it.
func checkWorkItemTagsMatchAPI(node, tag string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := witCatalogAccClient()
		if err != nil {
			return err
		}
		tags, err := witTagsListFromAPI(clients, res.Primary.Attributes["project_id"])
		if err != nil {
			return err
		}
		for _, apiTag := range *tags {
			if apiTag.Name == nil || *apiTag.Name != tag {
				continue
			}
			if apiTag.Id == nil {
				return fmt.Errorf("the live API returned tag %q without an id", tag)
			}
			return witCatalogAccListHas(node, "tags", "id", apiTag.Id.String())(s)
		}
		return fmt.Errorf("the live API does not list tag %q", tag)
	}
}

// captureWorkItemTagsEvidence persists a live GET of the project tags as demo
// evidence. Best-effort: a failure never fails the test.
func captureWorkItemTagsEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		clients, err := witCatalogAccClient()
		if err != nil {
			return nil //nolint:nilerr
		}
		projectID := res.Primary.Attributes["project_id"]
		tags, err := witTagsListFromAPI(clients, projectID)
		if err != nil {
			return nil //nolint:nilerr
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/tags?api-version=7.1", witCatalogAccOrgURL(), projectID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-workitem-tags", url, tags)
		return nil
	}
}
