//go:build (all || resource_workitemquery) && !exclude_resource_workitemquery

package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// workItemQueryMoveHCL renders two folders under My Queries and a query placed
// by `placement` (an HCL line such as `parent_id = ...`).
func workItemQueryMoveHCL(folderA, folderB, queryName, placement string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_workitemquery_folder" "a" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  area       = "My Queries"
}

resource "betterado_workitemquery_folder" "b" {
  project_id = data.betterado_project.test.id
  name       = %[3]q
  area       = "My Queries"
}

resource "betterado_workitemquery" "query" {
  project_id = data.betterado_project.test.id
  name       = %[4]q
  %[5]s
  wiql = %[6]q
}
`, SharedFixtureProjectName, folderA, folderB, queryName, placement, workItemQueryFlatWiql)
}

// workItemQueryMoveOutOfBand moves the query to the folder whose id is in
// folderID, the way the portal does: by posting the query id under the folder.
func workItemQueryMoveOutOfBand(t *testing.T, queryID, folderID *string) func() {
	return func() {
		clients, err := getQueryDirectClient()
		if err != nil {
			t.Fatalf("building client: %v", err)
		}
		id, err := uuid.Parse(*queryID)
		if err != nil {
			t.Fatalf("query id %q: %v", *queryID, err)
		}
		project := SharedFixtureProjectName
		_, err = clients.WorkItemTrackingClient.CreateQuery(context.Background(), workitemtracking.CreateQueryArgs{
			Project:     &project,
			Query:       folderID,
			PostedQuery: &workitemtracking.QueryHierarchyItem{Id: &id},
		})
		if err != nil {
			t.Fatalf("moving query %s to folder %s: %v", *queryID, *folderID, err)
		}
	}
}

// workItemQueryRememberAttr stores an attribute of a resource for a later step.
func workItemQueryRememberAttr(tfNode, attr string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		*into = res.Primary.Attributes[attr]
		return nil
	}
}

// TestAccWorkItemQuery_MovesBetweenFolders moves a query between folders and
// out of a folder to a root area by editing parent_id / area: the query keeps
// its id. A move made outside Terraform shows as a change and is moved back.
func TestAccWorkItemQuery_MovesBetweenFolders(t *testing.T) {
	folderA := testutils.GenerateResourceName()
	folderB := testutils.GenerateResourceName()
	queryName := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery.query"
	var queryID, folderAID string

	inA := "parent_id  = betterado_workitemquery_folder.a.id"
	inB := "parent_id  = betterado_workitemquery_folder.b.id"
	atRoot := `area       = "My Queries"`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemQueryMoveHCL(folderA, folderB, queryName, inA),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "parent_id", "betterado_workitemquery_folder.a", "id"),
					resource.TestCheckNoResourceAttr(tfNode, "area"),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+folderA+"/"+queryName),
					workItemQueryRememberID(tfNode, &queryID),
					workItemQueryRememberAttr("betterado_workitemquery_folder.a", "id", &folderAID),
				),
			},
			{
				Config:             workItemQueryMoveHCL(folderA, folderB, queryName, inA),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Folder to folder: moved in place.
			{
				Config: workItemQueryMoveHCL(folderA, folderB, queryName, inB),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "parent_id", "betterado_workitemquery_folder.b", "id"),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+folderB+"/"+queryName),
					workItemQuerySameID(tfNode, &queryID),
				),
			},
			// Moved to folder A outside Terraform: the refresh shows it.
			{
				PreConfig:          workItemQueryMoveOutOfBand(t, &queryID, &folderAID),
				Config:             workItemQueryMoveHCL(folderA, folderB, queryName, inB),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			// Applying the configuration moves it back.
			{
				Config: workItemQueryMoveHCL(folderA, folderB, queryName, inB),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "parent_id", "betterado_workitemquery_folder.b", "id"),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+folderB+"/"+queryName),
					workItemQuerySameID(tfNode, &queryID),
				),
			},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: []string{"wiql"},
			},
			// Folder to a root area: area replaces parent_id.
			{
				Config: workItemQueryMoveHCL(folderA, folderB, queryName, atRoot),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "area", "My Queries"),
					resource.TestCheckNoResourceAttr(tfNode, "parent_id"),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+queryName),
					workItemQuerySameID(tfNode, &queryID),
				),
			},
			{
				Config:             workItemQueryMoveHCL(folderA, folderB, queryName, atRoot),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemQuery_DestroyAfterDeletedOutOfBand destroys a query that was
// already deleted outside Terraform without failing.
func TestAccWorkItemQuery_DestroyAfterDeletedOutOfBand(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery.query"
	var id string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemQueryOptionsHCL(name, workItemQueryFlatWiql, ""),
				Check:  workItemQueryRememberID(tfNode, &id),
			},
			{
				PreConfig: func() {
					clients, err := getQueryDirectClient()
					if err != nil {
						t.Fatalf("building client: %v", err)
					}
					project := SharedFixtureProjectName
					if err := clients.WorkItemTrackingClient.DeleteQuery(context.Background(), workitemtracking.DeleteQueryArgs{
						Project: &project,
						Query:   &id,
					}); err != nil {
						t.Fatalf("deleting query %s out of band: %v", id, err)
					}
				},
				Config:  workItemQueryOptionsHCL(name, workItemQueryFlatWiql, ""),
				Destroy: true,
			},
		},
	})
}
