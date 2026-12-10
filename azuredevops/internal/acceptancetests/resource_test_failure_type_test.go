//go:build (all || resource_test_failure_type) && !exclude_resource_test_failure_type

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testresults"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccTestFailureType_basic creates a failure type in the shared fixture project,
// asserts it by read-back from the test results service, replaces it with a new name
// (the service has no update route), imports it and checks the destroy.
func TestAccTestFailureType_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	node := "betterado_test_failure_type.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testFailureTypeCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclTestFailureType(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "name", name),
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					testFailureTypeCheckListed(node, name),
				),
			},
			{Config: hclTestFailureType(name), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclTestFailureType(renamed),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "name", renamed),
					testFailureTypeCheckListed(node, renamed),
				),
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(node),
			},
		},
	})
}

func hclTestFailureType(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[2]q
}

resource "betterado_test_failure_type" "test" {
  project_id = data.betterado_project.project.id
  name       = %[1]q
}
`, name, SharedFixtureProjectName)
}

// testFailureTypeCheckListed asserts, straight from the service, that the project lists
// the failure type of the resource with the wanted name, and captures the GET as evidence.
func testFailureTypeCheckListed(node, wantName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("resource %s not found in state", node)
		}
		id, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("failure type id %q is not a number: %w", rs.Primary.ID, err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the direct client: %w", err)
		}
		list, err := clients.TestResultsClient.GetFailureTypes(context.Background(), testresults.GetFailureTypesArgs{Project: &projectID})
		if err != nil {
			return fmt.Errorf("listing failure types: %w", err)
		}
		if list == nil {
			return fmt.Errorf("listing failure types returned nothing")
		}
		for _, ft := range *list {
			if ft.Id != nil && *ft.Id == id {
				if ft.Name == nil || *ft.Name != wantName {
					return fmt.Errorf("failure type %d is named %v, want %q", id, ft.Name, wantName)
				}
				org := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
				org = org[strings.LastIndex(org, "/")+1:]
				url := fmt.Sprintf("https://vstmr.dev.azure.com/%s/%s/_apis/testresults/testfailuretype?api-version=7.1-preview.1", org, projectID)
				_ = testutils.CaptureLiveEvidence("acceptance-resource-test-failure-type", url, list)
				return nil
			}
		}
		return fmt.Errorf("failure type %d is not listed for project %s", id, projectID)
	}
}

func testFailureTypeCheckDestroyed(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the direct client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_test_failure_type" {
			continue
		}
		id, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("failure type id %q is not a number: %w", rs.Primary.ID, err)
		}
		projectID := rs.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			list, err := clients.TestResultsClient.GetFailureTypes(context.Background(), testresults.GetFailureTypesArgs{Project: &projectID})
			if err != nil {
				return fmt.Errorf("listing failure types after destroy: %w", err)
			}
			if list != nil {
				for _, ft := range *list {
					if ft.Id != nil && *ft.Id == id {
						return fmt.Errorf("failure type %d still exists after destroy", id)
					}
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
