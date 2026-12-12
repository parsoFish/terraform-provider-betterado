//go:build (all || resource_workitemquery) && !exclude_resource_workitemquery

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

// workItemQueryOptionsHCL renders a query in My Queries with the extra
// arguments the caller passes in (already formatted as HCL lines).
func workItemQueryOptionsHCL(name, wiql, options string) string {
	return workItemQueryAreaHCL(name, wiql, "My Queries", options)
}

// workItemQueryAreaHCL renders a query in the given root area.
func workItemQueryAreaHCL(name, wiql, area, options string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_workitemquery" "query" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  area       = %[5]q
  wiql       = %[3]q
%[4]s
}
`, SharedFixtureProjectName, name, wiql, options, area)
}

// TestAccWorkItemQuery_ColumnsAndSortFromWiql reads the columns and the sort
// order the service derives from the WIQL SELECT list and ORDER BY clause, and
// follows them when the WIQL changes.
func TestAccWorkItemQuery_ColumnsAndSortFromWiql(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery.query"
	first := "SELECT [System.Id], [System.Title], [System.State] FROM WorkItems " +
		"WHERE [System.TeamProject] = @project ORDER BY [System.Title] DESC"
	second := "SELECT [System.Id], [System.AssignedTo] FROM WorkItems " +
		"WHERE [System.TeamProject] = @project ORDER BY [System.State], [System.Id] DESC"
	var id string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemQueryOptionsHCL(name, first, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "columns.#", "3"),
					resource.TestCheckResourceAttr(tfNode, "columns.0", "System.Id"),
					resource.TestCheckResourceAttr(tfNode, "columns.1", "System.Title"),
					resource.TestCheckResourceAttr(tfNode, "columns.2", "System.State"),
					resource.TestCheckResourceAttr(tfNode, "sort_columns.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "sort_columns.0.field", "System.Title"),
					resource.TestCheckResourceAttr(tfNode, "sort_columns.0.descending", "true"),
					workItemQueryRememberID(tfNode, &id),
				),
			},
			{
				Config:             workItemQueryOptionsHCL(name, first, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: workItemQueryOptionsHCL(name, second, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "columns.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "columns.1", "System.AssignedTo"),
					resource.TestCheckResourceAttr(tfNode, "sort_columns.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "sort_columns.0.field", "System.State"),
					resource.TestCheckResourceAttr(tfNode, "sort_columns.0.descending", "false"),
					resource.TestCheckResourceAttr(tfNode, "sort_columns.1.field", "System.Id"),
					resource.TestCheckResourceAttr(tfNode, "sort_columns.1.descending", "true"),
					workItemQuerySameID(tfNode, &id),
				),
			},
			{
				Config:             workItemQueryOptionsHCL(name, second, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemQuery_IsPublicFollowsArea shows is_public is the visibility
// of the area: a value that contradicts it fails at plan time, a matching one
// applies, and moving the query between areas flips it in place.
func TestAccWorkItemQuery_IsPublicFollowsArea(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery.query"
	var id string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      workItemQueryAreaHCL(name, workItemQueryFlatWiql, "My Queries", "  is_public = true\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`derives is_public from the area`),
			},
			{
				Config: workItemQueryAreaHCL(name, workItemQueryFlatWiql, "Shared Queries", "  is_public = true\n"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_public", "true"),
					resource.TestCheckResourceAttr(tfNode, "path", "Shared Queries/"+name),
					workItemQueryRememberID(tfNode, &id),
				),
			},
			{
				Config:             workItemQueryAreaHCL(name, workItemQueryFlatWiql, "Shared Queries", "  is_public = true\n"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Moved to the other root area in place: the query keeps its id and
			// becomes private.
			{
				Config: workItemQueryAreaHCL(name, workItemQueryFlatWiql, "My Queries", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_public", "false"),
					resource.TestCheckResourceAttr(tfNode, "area", "My Queries"),
					resource.TestCheckResourceAttr(tfNode, "path", "My Queries/"+name),
					workItemQuerySameID(tfNode, &id),
				),
			},
			{
				Config:             workItemQueryAreaHCL(name, workItemQueryFlatWiql, "My Queries", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemQuery_LinkQuery reads the server-derived attributes of a
// one-hop link query.
func TestAccWorkItemQuery_LinkQuery(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery.query"
	wiql := "SELECT [System.Id] FROM WorkItemLinks WHERE ([Source].[System.TeamProject] = @project) " +
		"AND ([System.Links.LinkType] = 'System.LinkTypes.Hierarchy-Forward') " +
		"AND ([Target].[System.WorkItemType] = 'Task') MODE (MustContain)"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemQueryOptionsHCL(name, wiql, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "query_type", "oneHop"),
					resource.TestCheckResourceAttr(tfNode, "filter_options", "linksOneHopMustContain"),
					resource.TestCheckResourceAttrSet(tfNode, "source_clauses"),
					resource.TestCheckResourceAttrSet(tfNode, "target_clauses"),
					resource.TestCheckResourceAttrSet(tfNode, "link_clauses"),
					resource.TestCheckNoResourceAttr(tfNode, "clauses"),
				),
			},
			{
				Config:             workItemQueryOptionsHCL(name, wiql, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemQuery_TreeQuery reads the recursion option of a tree query.
func TestAccWorkItemQuery_TreeQuery(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery.query"
	wiql := "SELECT [System.Id] FROM WorkItemLinks WHERE ([Source].[System.TeamProject] = @project) " +
		"AND ([System.Links.LinkType] = 'System.LinkTypes.Hierarchy-Forward') " +
		"AND ([Target].[System.WorkItemType] = 'Task') MODE (Recursive)"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemQueryOptionsHCL(name, wiql, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "query_type", "tree"),
					resource.TestCheckResourceAttrSet(tfNode, "query_recursion_option"),
					resource.TestCheckResourceAttrSet(tfNode, "filter_options"),
				),
			},
			{
				Config:             workItemQueryOptionsHCL(name, wiql, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemQuery_InvalidWiql fails at plan time, before anything is
// created, when the service rejects the WIQL.
func TestAccWorkItemQuery_InvalidWiql(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      workItemQueryOptionsHCL(name, "SELECT [System.NoSuchField] FROM WorkItems WHERE [System.NoSuchField] = 1", ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid WIQL`),
			},
			{
				Config:      workItemQueryOptionsHCL(name, "this is not wiql", ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid WIQL`),
			},
		},
	})
}

// TestAccWorkItemQuery_RestoredWhenDeleted restores a query that was
// soft-deleted outside Terraform instead of leaving it deleted.
func TestAccWorkItemQuery_RestoredWhenDeleted(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "betterado_workitemquery.query"
	var id string

	deleteOutOfBand := func() {
		clients, err := getQueryDirectClient()
		if err != nil {
			t.Fatalf("building client: %v", err)
		}
		projectName := SharedFixtureProjectName
		err = clients.WorkItemTrackingClient.DeleteQuery(context.Background(), workitemtracking.DeleteQueryArgs{
			Project: &projectName,
			Query:   &id,
		})
		if err != nil {
			t.Fatalf("deleting query %s out of band: %v", id, err)
		}
	}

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
				PreConfig: deleteOutOfBand,
				Config:    workItemQueryOptionsHCL(name, workItemQueryFlatWiql, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "is_deleted", "false"),
					workItemQuerySameID(tfNode, &id),
					workItemQueryExistsInAPI(tfNode),
				),
			},
			{
				Config:             workItemQueryOptionsHCL(name, workItemQueryFlatWiql, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccWorkItemQuery_IsDeletedTrueRejected rejects is_deleted = true.
func TestAccWorkItemQuery_IsDeletedTrueRejected(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkQueryDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      workItemQueryOptionsHCL(name, workItemQueryFlatWiql, "  is_deleted = true\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`is_deleted only accepts false`),
			},
		},
	})
}

// workItemQueryExistsInAPI asserts the query is served by a plain GET, which
// does not return a soft-deleted query.
func workItemQueryExistsInAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		clients, err := getQueryDirectClient()
		if err != nil {
			return err
		}
		id, projectID := res.Primary.ID, res.Primary.Attributes["project_id"]
		_, err = clients.WorkItemTrackingClient.GetQuery(context.Background(), workitemtracking.GetQueryArgs{
			Project: &projectID,
			Query:   &id,
		})
		return err
	}
}
