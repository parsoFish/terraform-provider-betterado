//go:build (all || data_workitem_tags) && !exclude_data_workitem_tags

package acceptancetests

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// hclWorkItemTagsDataSource tags a work item with tag and, when withData is set,
// reads the project's tags after it exists.
func hclWorkItemTagsDataSource(title, tag string, withData bool) string {
	hcl := witCatalogAccProject() + fmt.Sprintf(`
resource "betterado_workitem" "tagged" {
  project_id = data.betterado_project.project.id
  type       = "Issue"
  title      = %[1]q
  tags       = [%[2]q]
}
`, title, tag)
	if !withData {
		return hcl
	}
	return hcl + `
data "betterado_workitem_tags" "project" {
  project_id = data.betterado_project.project.id
  depends_on = [betterado_workitem.tagged]
}
`
}

// workItemTagsAccStableListings is how many consecutive listings must show the tag.
const workItemTagsAccStableListings = 5

// workItemTagsAccListed waits until the project's tag listing, which the list
// data source reads, shows tag on several consecutive reads. The listing is
// served by replicas that catch up one at a time, so a listing taken right
// after the write, or one good read among bad ones, can still lack the tag.
func workItemTagsAccListed(tag string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources["data.betterado_project.project"]
		if !ok {
			return fmt.Errorf("the project data source is not in state")
		}
		clients, err := witCatalogAccClient()
		if err != nil {
			return err
		}
		project := res.Primary.ID
		return retry.Until(context.Background(), retry.Options{
			What:     fmt.Sprintf("the listing of project %s to show tag %q", project, tag),
			Timeout:  90 * time.Second,
			Interval: time.Second,
			Stable:   workItemTagsAccStableListings,
		}, func(context.Context) (bool, error) {
			tags, listErr := witTagsListFromAPI(clients, project)
			if listErr != nil {
				return false, listErr
			}
			for _, apiTag := range *tags {
				if apiTag.Name != nil && *apiTag.Name == tag {
					return true, nil
				}
			}
			return false, nil
		})
	}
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
			// Step 1: the tag alone, until the listing settles on showing it.
			{
				Config: hclWorkItemTagsDataSource(title, tag, false),
				Check:  workItemTagsAccListed(tag),
			},
			// Step 2: read the list data source.
			{
				Config: hclWorkItemTagsDataSource(title, tag, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(node, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					witCatalogAccListHas(node, "tags", "name", tag),
					checkWorkItemTagsMatchAPI(node, tag),
				),
			},
			// Idempotency: re-planning the same configuration produces no diff.
			{
				Config:   hclWorkItemTagsDataSource(title, tag, true),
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
