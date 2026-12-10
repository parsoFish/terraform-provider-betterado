//go:build (all || resource_workitemquery_folder) && !exclude_resource_workitemquery_folder

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// getQueryFolderDirectClient builds an AggregatedClient directly from AZDO env vars for
// use in CheckDestroy and evidence helpers (ProtoV6ProviderFactories does not expose Meta).
func getQueryFolderDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// checkQueryFolderDestroyed verifies all betterado_workitemquery_folder resources in state have
// been deleted from ADO after a destroy step.
func checkQueryFolderDestroyed(s *terraform.State) error {
	clients, err := getQueryFolderDirectClient()
	if err != nil {
		return fmt.Errorf("checkQueryFolderDestroyed: failed to build ADO client: %v", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitemquery_folder" {
			continue
		}
		id := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			_, err := clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{
				Project: &projectID,
				Query:   &id,
			})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil // expected
				}
				return fmt.Errorf("error reading query folder %s after destroy: %v", id, err)
			}
			return fmt.Errorf("query folder %s still exists after destroy", id)
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureQueryFolderEvidence performs a live API GET of the created folder and persists
// the response as forge demo live-evidence. Best-effort: failure never fails the test.
func captureQueryFolderEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		id := res.Primary.ID
		projectID := res.Primary.Attributes["project_id"]
		clients, err := getQueryFolderDirectClient()
		if err != nil {
			return nil //nolint:nilerr // best-effort
		}
		q, err := clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{
			Project: &projectID,
			Query:   &id,
		})
		if err != nil || q == nil {
			return nil //nolint:nilerr // best-effort
		}
		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		if len(orgURL) > 0 && orgURL[len(orgURL)-1] == '/' {
			orgURL = orgURL[:len(orgURL)-1]
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/queries/%s?api-version=7.1", orgURL, projectID, id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemquery-folder", url, q)
		return nil
	}
}

// queryFolderImportID builds the "<project_id>/<folder_id>" import ID of a folder in state.
func queryFolderImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return res.Primary.Attributes["project_id"] + "/" + res.Primary.ID, nil
	}
}

// queryFolderRememberID stores the folder id of the first step into *dst; queryFolderSameID
// asserts a later step still sees the same id (an in-place update, not a replacement).
func queryFolderRememberID(tfNode string, dst *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		*dst = res.Primary.ID
		return nil
	}
}

func queryFolderSameID(tfNode string, want *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		if res.Primary.ID != *want {
			return fmt.Errorf("%s was replaced: id %s, want %s", tfNode, res.Primary.ID, *want)
		}
		return nil
	}
}

// queryFolderLive reads a folder straight from the API (with children one level down).
func queryFolderLive(tfNode string, s *terraform.State) (*workitemtracking.QueryHierarchyItem, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	clients, err := getQueryFolderDirectClient()
	if err != nil {
		return nil, err
	}
	projectID := res.Primary.Attributes["project_id"]
	id := res.Primary.ID
	depth := 1
	return clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{
		Project: &projectID,
		Query:   &id,
		Depth:   &depth,
	})
}

// queryFolderCheckLivePath asserts the API reports wantPath for the folder.
func queryFolderCheckLivePath(tfNode, wantPath string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		q, err := queryFolderLive(tfNode, s)
		if err != nil {
			return err
		}
		if q.Path == nil || *q.Path != wantPath {
			return fmt.Errorf("live path of %s is %v, want %q", tfNode, q.Path, wantPath)
		}
		return nil
	}
}

// queryFolderDeleteOutOfBand soft-deletes the folder behind tfNode through the API, as a
// portal user would, to exercise drift detection and restore.
func queryFolderDeleteOutOfBand(tfNode string, ref *string) func() {
	return func() {
		clients, err := getQueryFolderDirectClient()
		if err != nil {
			panic(fmt.Sprintf("queryFolderDeleteOutOfBand: %v", err))
		}
		projectID := queryFolderProjectID(clients)
		if err := clients.WorkItemTrackingClient.DeleteQuery(context.Background(), workitemtracking.DeleteQueryArgs{
			Project: &projectID,
			Query:   ref,
		}); err != nil {
			panic(fmt.Sprintf("queryFolderDeleteOutOfBand(%s): %v", tfNode, err))
		}
	}
}

// queryFolderProjectID resolves the shared fixture project id.
func queryFolderProjectID(clients *client.AggregatedClient) string {
	name := SharedFixtureProjectName
	p, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{ProjectId: &name})
	if err != nil || p == nil || p.Id == nil {
		panic(fmt.Sprintf("queryFolderProjectID: cannot resolve %s: %v", name, err))
	}
	return p.Id.String()
}

// TestAccWorkItemQueryFolder_UnderArea creates a work item query folder under "My Queries" in the
// shared fixture project, performs a full read-back (path, flags, audit metadata), captures
// live evidence, verifies idempotency, renames it in place, then imports it and destroys.
func TestAccWorkItemQueryFolder_UnderArea(t *testing.T) {
	folderName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery_folder.folder"
	var firstID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryFolderDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemQueryFolderShared(folderName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttr(tfNode, "name", folderName),
					resource.TestCheckResourceAttr(tfNode, "area", "My Queries"),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+folderName),
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "false"),
					resource.TestCheckResourceAttr(tfNode, "has_children", "false"),
					resource.TestCheckResourceAttr(tfNode, "children.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "is_public", "false"),
					resource.TestCheckResourceAttrSet(tfNode, "created_by"),
					resource.TestCheckResourceAttrSet(tfNode, "created_date"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_by"),
					resource.TestCheckResourceAttrSet(tfNode, "last_modified_date"),
					queryFolderRememberID(tfNode, &firstID),
					captureQueryFolderEvidence(tfNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclWorkItemQueryFolderShared(folderName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: queryFolderImportID(tfNode),
			},
			// Rename in place: same id, new name and path.
			{
				Config: hclWorkItemQueryFolderShared(renamed),
				Check: resource.ComposeTestCheckFunc(
					queryFolderSameID(tfNode, &firstID),
					resource.TestCheckResourceAttr(tfNode, "name", renamed),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+renamed),
					queryFolderCheckLivePath(tfNode, "My Queries/"+renamed),
				),
			},
			{
				Config:             hclWorkItemQueryFolderShared(renamed),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemQueryFolder_NestedMove nests a folder with parent_id, then renames it and
// moves it between parents and back to a root area, always in place (same id).
func TestAccWorkItemQueryFolder_NestedMove(t *testing.T) {
	parentName := testutils.GenerateResourceName()
	otherName := testutils.GenerateResourceName()
	childName := testutils.GenerateResourceName()
	childRenamed := testutils.GenerateResourceName()
	childNode := "betterado_workitemquery_folder.child"
	otherNode := "betterado_workitemquery_folder.other"
	var childID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryFolderDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemQueryFolderNested(parentName, otherName, childName, "parent_id = betterado_workitemquery_folder.parent.id"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(childNode, "parent_id", "betterado_workitemquery_folder.parent", "id"),
					resource.TestCheckNoResourceAttr(childNode, "area"),
					resource.TestCheckResourceAttr(childNode, "path", "My Queries/"+parentName+"/"+childName),
					queryFolderRememberID(childNode, &childID),
				),
			},
			{
				Config:             hclWorkItemQueryFolderNested(parentName, otherName, childName, "parent_id = betterado_workitemquery_folder.parent.id"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      childNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: queryFolderImportID(childNode),
			},
			// Rename in place under the same parent; the parent now reports its child.
			{
				Config: hclWorkItemQueryFolderNested(parentName, otherName, childRenamed, "parent_id = betterado_workitemquery_folder.parent.id"),
				Check: resource.ComposeTestCheckFunc(
					queryFolderSameID(childNode, &childID),
					resource.TestCheckResourceAttr(childNode, "name", childRenamed),
					resource.TestCheckResourceAttr(childNode, "path", "My Queries/"+parentName+"/"+childRenamed),
					resource.TestCheckResourceAttr("betterado_workitemquery_folder.parent", "has_children", "true"),
					resource.TestCheckResourceAttr("betterado_workitemquery_folder.parent", "children.#", "1"),
				),
			},
			// Move to another parent folder.
			{
				Config: hclWorkItemQueryFolderNested(parentName, otherName, childRenamed, "parent_id = betterado_workitemquery_folder.other.id"),
				Check: resource.ComposeTestCheckFunc(
					queryFolderSameID(childNode, &childID),
					resource.TestCheckResourceAttrPair(childNode, "parent_id", otherNode, "id"),
					resource.TestCheckResourceAttr(childNode, "path", "My Queries/"+otherName+"/"+childRenamed),
					queryFolderCheckLivePath(childNode, "My Queries/"+otherName+"/"+childRenamed),
				),
			},
			{
				Config:             hclWorkItemQueryFolderNested(parentName, otherName, childRenamed, "parent_id = betterado_workitemquery_folder.other.id"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Move to a root area: the other folder now lists the moved child.
			{
				Config: hclWorkItemQueryFolderNested(parentName, otherName, childRenamed, `area = "My Queries"`),
				Check: resource.ComposeTestCheckFunc(
					queryFolderSameID(childNode, &childID),
					resource.TestCheckResourceAttr(childNode, "area", "My Queries"),
					resource.TestCheckNoResourceAttr(childNode, "parent_id"),
					resource.TestCheckResourceAttr(childNode, "path", "My Queries/"+childRenamed),
					queryFolderCheckLivePath(childNode, "My Queries/"+childRenamed),
				),
			},
			{
				Config:             hclWorkItemQueryFolderNested(parentName, otherName, childRenamed, `area = "My Queries"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemQueryFolder_SharedArea creates a folder under "Shared Queries" (public) and
// moves it to "My Queries" (private): is_public follows the root area and is read-only.
func TestAccWorkItemQueryFolder_SharedArea(t *testing.T) {
	folderName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery_folder.folder"
	var folderID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryFolderDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemQueryFolderInArea(folderName, "Shared Queries"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "area", "Shared Queries"),
					resource.TestCheckResourceAttr(tfNode, "path", "Shared Queries/"+folderName),
					resource.TestCheckResourceAttr(tfNode, "is_public", "true"),
					queryFolderRememberID(tfNode, &folderID),
				),
			},
			{
				Config:             hclWorkItemQueryFolderInArea(folderName, "Shared Queries"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: queryFolderImportID(tfNode),
			},
			{
				Config: hclWorkItemQueryFolderInArea(folderName, "My Queries"),
				Check: resource.ComposeTestCheckFunc(
					queryFolderSameID(tfNode, &folderID),
					resource.TestCheckResourceAttr(tfNode, "area", "My Queries"),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+folderName),
					resource.TestCheckResourceAttr(tfNode, "is_public", "false"),
					queryFolderCheckLivePath(tfNode, "My Queries/"+folderName),
				),
			},
			{
				Config:             hclWorkItemQueryFolderInArea(folderName, "My Queries"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemQueryFolder_SoftDelete deletes the folder outside Terraform and expects the
// next apply to restore it (same id), then soft-deletes it through is_deleted and restores it again.
func TestAccWorkItemQueryFolder_SoftDelete(t *testing.T) {
	folderName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery_folder.folder"
	var folderID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryFolderDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemQueryFolderDeleted(folderName, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "false"),
					queryFolderRememberID(tfNode, &folderID),
				),
			},
			// Out-of-band delete: refresh sees is_deleted = true, the apply restores the folder.
			{
				PreConfig: func() { queryFolderDeleteOutOfBand(tfNode, &folderID)() },
				Config:    hclWorkItemQueryFolderDeleted(folderName, false),
				Check: resource.ComposeTestCheckFunc(
					queryFolderSameID(tfNode, &folderID),
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "false"),
					resource.TestCheckResourceAttr(tfNode, "name", folderName),
					queryFolderCheckLivePath(tfNode, "My Queries/"+folderName),
				),
			},
			{
				Config:             hclWorkItemQueryFolderDeleted(folderName, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Soft-delete through the attribute.
			{
				Config: hclWorkItemQueryFolderDeleted(folderName, true),
				Check: resource.ComposeTestCheckFunc(
					queryFolderSameID(tfNode, &folderID),
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "true"),
				),
			},
			{
				Config:             hclWorkItemQueryFolderDeleted(folderName, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Restore it again.
			{
				Config: hclWorkItemQueryFolderDeleted(folderName, false),
				Check: resource.ComposeTestCheckFunc(
					queryFolderSameID(tfNode, &folderID),
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "false"),
				),
			},
		},
	})
}

// TestAccWorkItemQueryFolder_Children puts a query in a folder and expects the folder to
// report it after the next refresh.
func TestAccWorkItemQueryFolder_Children(t *testing.T) {
	folderName := testutils.GenerateResourceName()
	queryName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery_folder.folder"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryFolderDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWorkItemQueryFolderWithQuery(folderName, queryName),
			},
			// The refresh at the start of this step picks up the query created in the last one.
			{
				Config: hclWorkItemQueryFolderWithQuery(folderName, queryName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "has_children", "true"),
					resource.TestCheckResourceAttr(tfNode, "children.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "children.0.name", queryName),
					resource.TestCheckResourceAttr(tfNode, "children.0.is_folder", "false"),
					resource.TestCheckResourceAttrPair(tfNode, "children.0.id", "betterado_workitemquery.query", "id"),
				),
			},
		},
	})
}

// TestAccWorkItemQueryFolder_ImportInvalidID rejects an import ID that is not "<project_id>/<folder_id>".
func TestAccWorkItemQueryFolder_ImportInvalidID(t *testing.T) {
	folderName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryFolderDestroyed,
		Steps: []resource.TestStep{
			{Config: hclWorkItemQueryFolderShared(folderName)},
			{
				ResourceName:  "betterado_workitemquery_folder.folder",
				ImportState:   true,
				ImportStateId: "not-a-valid-id",
				ExpectError:   regexp.MustCompile(`Expected "<project_id>/<folder_id>"`),
			},
		},
	})
}

const hclWorkItemQueryFolderProject = `
data "betterado_project" "test" {
  name = %q
}
`

// hclWorkItemQueryFolderShared creates a work item query folder in the PERSISTENT shared fixture
// project (SharedFixtureProjectName) to avoid the 1000-project ADO org cap.
func hclWorkItemQueryFolderShared(folderName string) string {
	return fmt.Sprintf(hclWorkItemQueryFolderProject+`
resource "betterado_workitemquery_folder" "folder" {
  project_id = data.betterado_project.test.id
  name       = %q
  area       = "My Queries"
}
`, SharedFixtureProjectName, folderName)
}

// hclWorkItemQueryFolderNested declares two sibling folders and a child whose placement
// (a "parent_id = ..." or "area = ..." line) is supplied by the caller.
func hclWorkItemQueryFolderNested(parentName, otherName, childName, placement string) string {
	return fmt.Sprintf(hclWorkItemQueryFolderProject+`
resource "betterado_workitemquery_folder" "parent" {
  project_id = data.betterado_project.test.id
  name       = %q
  area       = "My Queries"
}

resource "betterado_workitemquery_folder" "other" {
  project_id = data.betterado_project.test.id
  name       = %q
  area       = "My Queries"
}

resource "betterado_workitemquery_folder" "child" {
  project_id = data.betterado_project.test.id
  name       = %q
  %s
}
`, SharedFixtureProjectName, parentName, otherName, childName, placement)
}

func hclWorkItemQueryFolderInArea(folderName, area string) string {
	return fmt.Sprintf(hclWorkItemQueryFolderProject+`
resource "betterado_workitemquery_folder" "folder" {
  project_id = data.betterado_project.test.id
  name       = %q
  area       = %q
}
`, SharedFixtureProjectName, folderName, area)
}

func hclWorkItemQueryFolderDeleted(folderName string, deleted bool) string {
	return fmt.Sprintf(hclWorkItemQueryFolderProject+`
resource "betterado_workitemquery_folder" "folder" {
  project_id = data.betterado_project.test.id
  name       = %q
  area       = "My Queries"
  is_deleted = %t
}
`, SharedFixtureProjectName, folderName, deleted)
}

func hclWorkItemQueryFolderWithQuery(folderName, queryName string) string {
	return fmt.Sprintf(hclWorkItemQueryFolderProject+`
resource "betterado_workitemquery_folder" "folder" {
  project_id = data.betterado_project.test.id
  name       = %q
  area       = "My Queries"
}

resource "betterado_workitemquery" "query" {
  project_id = data.betterado_project.test.id
  name       = %q
  parent_id  = betterado_workitemquery_folder.folder.id
  wiql       = "SELECT [System.Id] FROM WorkItems WHERE [System.TeamProject] = @project"
}
`, SharedFixtureProjectName, folderName, queryName)
}
