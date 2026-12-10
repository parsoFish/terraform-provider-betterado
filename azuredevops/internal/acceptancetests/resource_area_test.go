//go:build (all || resource_area) && !exclude_resource_area

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// areaResourceLive reads the area node behind a resource address straight from the
// API, by its path, and returns it with the project id.
func areaResourceLive(s *terraform.State, tfNode string) (*workitemtracking.WorkItemClassificationNode, string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	projectID := res.Primary.Attributes["project_id"]
	apiPath := strings.Trim(res.Primary.Attributes["full_path"], "/")
	clients, err := getAreaDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("building ADO client: %w", err)
	}
	structure := workitemtracking.TreeStructureGroupValues.Areas
	node, err := clients.WorkItemTrackingClient.GetClassificationNode(context.Background(), workitemtracking.GetClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structure,
		Path:           &apiPath,
	})
	if err != nil {
		return nil, projectID, fmt.Errorf("reading area %q: %w", apiPath, err)
	}
	return node, projectID, nil
}

// checkAreaLive asserts the node the API serves at the state's full_path has the
// state's name, GUID and integer id.
func checkAreaLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		node, projectID, err := areaResourceLive(s, tfNode)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[tfNode].Primary.Attributes
		if node.Name == nil || *node.Name != attrs["name"] {
			return fmt.Errorf("live name %v, state name %q", node.Name, attrs["name"])
		}
		if node.Identifier == nil || node.Identifier.String() != attrs["id"] {
			return fmt.Errorf("live identifier %v, state id %q", node.Identifier, attrs["id"])
		}
		if node.Id == nil || strconv.Itoa(*node.Id) != attrs["node_id"] {
			return fmt.Errorf("live id %v, state node_id %q", node.Id, attrs["node_id"])
		}
		if node.StructureType == nil || *node.StructureType != workitemtracking.TreeNodeStructureTypeValues.Area {
			return fmt.Errorf("live structure type %v, want area", node.StructureType)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/wit/classificationnodes/areas/%s?api-version=7.1", orgURL, projectID, strings.Trim(attrs["full_path"], "/"))
		_ = testutils.CaptureLiveEvidence("acceptance-resource-area", url, node)
		return nil
	}
}

// areaIDRecorder remembers the id of an area across steps so a later step can
// assert a rename or a move kept the same node.
type areaIDRecorder struct{ id, nodeID string }

func (r *areaIDRecorder) record(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		r.id, r.nodeID = res.Primary.Attributes["id"], res.Primary.Attributes["node_id"]
		return nil
	}
}

func (r *areaIDRecorder) assertSame(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		if res.Primary.Attributes["id"] != r.id || res.Primary.Attributes["node_id"] != r.nodeID {
			return fmt.Errorf("area changed identity: was %s/%s, now %s/%s", r.id, r.nodeID, res.Primary.Attributes["id"], res.Primary.Attributes["node_id"])
		}
		return nil
	}
}

// checkAreaDestroyed asserts every betterado_area in state is gone from the API.
func checkAreaDestroyed(s *terraform.State) error {
	clients, err := getAreaDirectClient()
	if err != nil {
		return fmt.Errorf("checkAreaDestroyed: building ADO client: %w", err)
	}
	structure := workitemtracking.TreeStructureGroupValues.Areas
	for address, res := range s.RootModule().Resources {
		// The data source shares the type name; only managed resources can be dangling.
		if res.Type != "betterado_area" || strings.HasPrefix(address, "data.") {
			continue
		}
		projectID := res.Primary.Attributes["project_id"]
		apiPath := strings.Trim(res.Primary.Attributes["full_path"], "/")
		err := testutils.EventuallyGone(func() error {
			_, getErr := clients.WorkItemTrackingClient.GetClassificationNode(context.Background(), workitemtracking.GetClassificationNodeArgs{
				Project:        &projectID,
				StructureGroup: &structure,
				Path:           &apiPath,
			})
			if getErr == nil {
				return fmt.Errorf("area %q in project %s still exists", apiPath, projectID)
			}
			if utils.ResponseWasNotFound(getErr) {
				return nil
			}
			return fmt.Errorf("checking area %q: %w", apiPath, getErr)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func areaSharedProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %q
}
`, SharedFixtureProjectName)
}

// hclAreaTree is a parent area and a child under it.
func hclAreaTree(parent, child string) string {
	return areaSharedProjectHCL() + fmt.Sprintf(`
resource "betterado_area" "parent" {
  project_id = data.betterado_project.shared.id
  name       = %[1]q
}

resource "betterado_area" "child" {
  project_id = data.betterado_project.shared.id
  path       = betterado_area.parent.full_path
  name       = %[2]q
}
`, parent, child)
}

// hclAreaMovable puts the child under whichever of two parents moveToSecond selects.
func hclAreaMovable(first, second, child string, moveToSecond bool) string {
	parent := "first"
	if moveToSecond {
		parent = "second"
	}
	return areaSharedProjectHCL() + fmt.Sprintf(`
resource "betterado_area" "first" {
  project_id = data.betterado_project.shared.id
  name       = %[1]q
}

resource "betterado_area" "second" {
  project_id = data.betterado_project.shared.id
  name       = %[2]q
}

resource "betterado_area" "child" {
  project_id = data.betterado_project.shared.id
  path       = betterado_area.%[4]s.full_path
  name       = %[3]q
}
`, first, second, child, parent)
}

func areaImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return rs.Primary.Attributes["project_id"] + rs.Primary.Attributes["full_path"], nil
	}
}

// TestAccAreaResource_basic creates a parent and a nested child area in the shared
// fixture project, reads them back from the API, re-plans, and imports the child.
func TestAccAreaResource_basic(t *testing.T) {
	parent := testutils.GenerateResourceName()
	child := testutils.GenerateResourceName()
	parentNode, childNode := "betterado_area.parent", "betterado_area.child"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAreaDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAreaTree(parent, child),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(parentNode, "id"),
					resource.TestCheckResourceAttrSet(parentNode, "node_id"),
					resource.TestCheckResourceAttr(parentNode, "name", parent),
					resource.TestCheckResourceAttr(parentNode, "path", "/"),
					resource.TestCheckResourceAttr(parentNode, "full_path", "/"+parent),
					resource.TestCheckResourceAttrSet(childNode, "id"),
					resource.TestCheckResourceAttrSet(childNode, "node_id"),
					resource.TestCheckResourceAttr(childNode, "name", child),
					resource.TestCheckResourceAttr(childNode, "path", "/"+parent),
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+parent+"/"+child),
					resource.TestCheckResourceAttrPair(childNode, "project_id", "data.betterado_project.shared", "id"),
					checkAreaLive(parentNode),
					checkAreaLive(childNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclAreaTree(parent, child),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<project_id>/<area path>".
			{
				ResourceName:      childNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: areaImportID(childNode),
			},
			{
				ResourceName:      parentNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: areaImportID(parentNode),
			},
		},
	})
}

// TestAccAreaResource_renameAndMove renames an area, then moves it under another
// parent, then does both: each is an in-place update of the same node.
func TestAccAreaResource_renameAndMove(t *testing.T) {
	first := testutils.GenerateResourceName()
	second := testutils.GenerateResourceName()
	child := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	childNode := "betterado_area.child"
	var ident areaIDRecorder
	update := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(childNode, plancheck.ResourceActionUpdate)},
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAreaDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAreaMovable(first, second, child, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+first+"/"+child),
					ident.record(childNode),
					checkAreaLive(childNode),
				),
			},
			// Rename in place.
			{
				Config:           hclAreaMovable(first, second, renamed, false),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(childNode, "name", renamed),
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+first+"/"+renamed),
					ident.assertSame(childNode),
					checkAreaLive(childNode),
				),
			},
			{
				Config:             hclAreaMovable(first, second, renamed, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Move under the other parent.
			{
				Config:           hclAreaMovable(first, second, renamed, true),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(childNode, "path", "/"+second),
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+second+"/"+renamed),
					ident.assertSame(childNode),
					checkAreaLive(childNode),
				),
			},
			{
				Config:             hclAreaMovable(first, second, renamed, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Rename and move together.
			{
				Config:           hclAreaMovable(first, second, child, false),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+first+"/"+child),
					ident.assertSame(childNode),
					checkAreaLive(childNode),
				),
			},
			{
				Config:             hclAreaMovable(first, second, child, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccAreaResource_validation rejects names and paths the API would reject,
// at plan time and without calling the API.
func TestAccAreaResource_validation(t *testing.T) {
	cfg := func(name, path string) string {
		return areaSharedProjectHCL() + fmt.Sprintf(`
resource "betterado_area" "bad" {
  project_id = data.betterado_project.shared.id
  name       = %q
  path       = %q
}
`, name, path)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: cfg("a/b", "/"), PlanOnly: true, ExpectError: regexp.MustCompile(`must not contain any of`)},
			{Config: cfg("ok", "Team"), PlanOnly: true, ExpectError: regexp.MustCompile(`absolute path`)},
			{Config: cfg("ok", "/Team/"), PlanOnly: true, ExpectError: regexp.MustCompile(`absolute path`)},
		},
	})
}
