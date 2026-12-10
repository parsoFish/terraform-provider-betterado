//go:build (all || resource_workitem_tag) && !exclude_resource_workitem_tag

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// workItemTagAccClient builds an AggregatedClient from the AZDO env vars, for the
// read-back and destroy checks (the provider factories do not expose Meta).
func workItemTagAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// workItemTagAccHCL tags a work item of the shared fixture project and adopts the
// tag. The work item ignores later changes to its tags: renaming the tag renames
// it on the work item too.
func workItemTagAccHCL(tag, tagResourceName string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%[1]s"
}

resource "betterado_workitem" "test" {
  project_id = data.betterado_project.project.id
  title      = "%[2]s"
  type       = "Task"
  tags       = ["%[2]s"]

  lifecycle {
    ignore_changes = [tags]
  }
}

resource "betterado_workitem_tag" "test" {
  project_id = data.betterado_project.project.id
  name       = "%[3]s"

  depends_on = [betterado_workitem.test]
}
`, SharedFixtureProjectName, tag, tagResourceName)
}

// workItemTagAccLive reads the tag behind a resource node straight from the API.
func workItemTagAccLive(s *terraform.State, node string) (*workitemtracking.WorkItemTagDefinition, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", node)
	}
	clients, err := workItemTagAccClient()
	if err != nil {
		return nil, err
	}
	project, id := res.Primary.Attributes["project_id"], res.Primary.ID
	return clients.WorkItemTrackingClient.GetTag(context.Background(), workitemtracking.GetTagArgs{Project: &project, TagIdOrName: &id})
}

// workItemTagAccCheckLive asserts the live tag carries the name and the id of the
// state, and captures the evidence. The service shows a rename a few seconds late,
// so the name is awaited rather than read once.
func workItemTagAccCheckLive(node, wantName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var tag *workitemtracking.WorkItemTagDefinition
		err := testutils.EventuallyGone(func() error {
			var getErr error
			tag, getErr = workItemTagAccLive(s, node)
			if getErr != nil {
				return getErr
			}
			if tag.Name == nil || *tag.Name != wantName {
				return fmt.Errorf("live tag name = %q, want %q", converter.ToString(tag.Name, ""), wantName)
			}
			return nil
		})
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[node].Primary.Attributes
		if tag.Id == nil || tag.Id.String() != s.RootModule().Resources[node].Primary.ID {
			return fmt.Errorf("live tag id = %v, want %s", tag.Id, s.RootModule().Resources[node].Primary.ID)
		}
		if tag.LastUpdated == nil || attrs["last_updated"] == "" {
			return fmt.Errorf("last_updated must be set (live %v, state %q)", tag.LastUpdated, attrs["last_updated"])
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/tags/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"], tag.Id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitem_tag", url, tag)
		return nil
	}
}

// workItemTagAccDestroyed asserts every tag of the state is gone from the service.
func workItemTagAccDestroyed(s *terraform.State) error {
	clients, err := workItemTagAccClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitem_tag" {
			continue
		}
		project, id := res.Primary.Attributes["project_id"], res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			_, getErr := clients.WorkItemTrackingClient.GetTag(context.Background(), workitemtracking.GetTagArgs{Project: &project, TagIdOrName: &id})
			if getErr == nil {
				return fmt.Errorf("tag %s still exists after destroy", id)
			}
			if utils.ResponseWasNotFound(getErr) {
				return nil
			}
			return fmt.Errorf("reading tag %s after destroy: %w", id, getErr)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// TestAccWorkItemTag_basic adopts the tag a work item created, renames it in
// place, imports it and destroys it.
func TestAccWorkItemTag_basic(t *testing.T) {
	tag := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	node := "betterado_workitem_tag.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             workItemTagAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemTagAccHCL(tag, tag),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(node, "name", tag),
					resource.TestCheckResourceAttrSet(node, "last_updated"),
					workItemTagAccCheckLive(node, tag),
				),
			},
			{
				Config:             workItemTagAccHCL(tag, tag),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				// The service's replicas report last_updated a few milliseconds apart
				// for the same tag, so the timestamp cannot be compared across reads.
				ImportStateVerifyIgnore: []string{"last_updated"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[node]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", node)
					}
					return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.ID, nil
				},
			},
			// Import by tag name.
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				// The service's replicas report last_updated a few milliseconds apart
				// for the same tag, so the timestamp cannot be compared across reads.
				ImportStateVerifyIgnore: []string{"last_updated"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[node]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", node)
					}
					return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.Attributes["name"], nil
				},
			},
			// Rename in place: the same tag definition, a new name.
			{
				Config: workItemTagAccHCL(tag, renamed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(node, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "name", renamed),
					workItemTagAccCheckLive(node, renamed),
				),
			},
			{
				Config:             workItemTagAccHCL(tag, renamed),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemTag_invalidName: a name the service would refuse is refused at plan time.
func TestAccWorkItemTag_invalidName(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_workitem_tag" "test" {
  project_id = "00000000-0000-0000-0000-000000000001"
  name       = "one,two"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`cannot contain ','`),
			},
		},
	})
}
