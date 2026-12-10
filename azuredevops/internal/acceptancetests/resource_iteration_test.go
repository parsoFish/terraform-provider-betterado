//go:build (all || resource_iteration) && !exclude_resource_iteration

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// iterationResourceLive reads the iteration node behind a resource address straight from the
// API, by its path, and returns it with the project id.
func iterationResourceLive(s *terraform.State, tfNode string) (*workitemtracking.WorkItemClassificationNode, string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	projectID := res.Primary.Attributes["project_id"]
	apiPath := strings.Trim(res.Primary.Attributes["full_path"], "/")
	clients, err := getIterationDirectClient()
	if err != nil {
		return nil, "", fmt.Errorf("building ADO client: %w", err)
	}
	structure := workitemtracking.TreeStructureGroupValues.Iterations
	node, err := clients.WorkItemTrackingClient.GetClassificationNode(context.Background(), workitemtracking.GetClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structure,
		Path:           &apiPath,
	})
	if err != nil {
		return nil, projectID, fmt.Errorf("reading iteration %q: %w", apiPath, err)
	}
	return node, projectID, nil
}

// checkIterationLive asserts the node the API serves at the state's full_path has the
// state's name, GUID and integer id.
func checkIterationLive(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		node, projectID, err := iterationResourceLive(s, tfNode)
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
		if node.StructureType == nil || *node.StructureType != workitemtracking.TreeNodeStructureTypeValues.Iteration {
			return fmt.Errorf("live structure type %v, want iteration", node.StructureType)
		}
		for stateKey, apiKey := range map[string]string{"start_date": "startDate", "finish_date": "finishDate"} {
			if err := iterationCompareLiveDate(node, apiKey, attrs[stateKey]); err != nil {
				return fmt.Errorf("%s: %w", stateKey, err)
			}
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/%s/_apis/wit/classificationnodes/iterations/%s?api-version=7.1", orgURL, projectID, strings.Trim(attrs["full_path"], "/"))
		_ = testutils.CaptureLiveEvidence("acceptance-resource-iteration", url, node)
		return nil
	}
}

// iterationCompareLiveDate asserts the node's attribute holds the same instant as the state's
// date, or holds none when the state's date is empty.
func iterationCompareLiveDate(node *workitemtracking.WorkItemClassificationNode, apiKey, stateValue string) error {
	live := ""
	if node.Attributes != nil {
		if v, ok := (*node.Attributes)[apiKey].(string); ok {
			live = v
		}
	}
	if stateValue == "" {
		if live != "" {
			return fmt.Errorf("live node has %q, state has none", live)
		}
		return nil
	}
	want, err := time.Parse(time.RFC3339, stateValue)
	if err != nil {
		return fmt.Errorf("state value %q: %w", stateValue, err)
	}
	got, err := time.Parse(time.RFC3339, live)
	if err != nil {
		return fmt.Errorf("live value %q: %w", live, err)
	}
	if !got.Equal(want) {
		return fmt.Errorf("live %s, state %s", got, want)
	}
	return nil
}

// iterationIDRecorder remembers the id of an iteration across steps so a later step can
// assert a rename or a move kept the same node.
type iterationIDRecorder struct{ id, nodeID string }

func (r *iterationIDRecorder) record(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		r.id, r.nodeID = res.Primary.Attributes["id"], res.Primary.Attributes["node_id"]
		return nil
	}
}

func (r *iterationIDRecorder) assertSame(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		if res.Primary.Attributes["id"] != r.id || res.Primary.Attributes["node_id"] != r.nodeID {
			return fmt.Errorf("iteration changed identity: was %s/%s, now %s/%s", r.id, r.nodeID, res.Primary.Attributes["id"], res.Primary.Attributes["node_id"])
		}
		return nil
	}
}

// checkIterationDestroyed asserts every betterado_iteration in state is gone from the API.
func checkIterationDestroyed(s *terraform.State) error {
	clients, err := getIterationDirectClient()
	if err != nil {
		return fmt.Errorf("checkIterationDestroyed: building ADO client: %w", err)
	}
	structure := workitemtracking.TreeStructureGroupValues.Iterations
	for address, res := range s.RootModule().Resources {
		// The data source shares the type name; only managed resources can be dangling.
		if res.Type != "betterado_iteration" || strings.HasPrefix(address, "data.") {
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
				return fmt.Errorf("iteration %q in project %s still exists", apiPath, projectID)
			}
			if utils.ResponseWasNotFound(getErr) {
				return nil
			}
			return fmt.Errorf("checking iteration %q: %w", apiPath, getErr)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func iterationSharedProjectHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %q
}
`, SharedFixtureProjectName)
}

// hclIterationTree is a parent iteration and a child under it.
func hclIterationTree(parent, child string) string {
	return iterationSharedProjectHCL() + fmt.Sprintf(`
resource "betterado_iteration" "parent" {
  project_id = data.betterado_project.shared.id
  name       = %[1]q
}

resource "betterado_iteration" "child" {
  project_id = data.betterado_project.shared.id
  path       = betterado_iteration.parent.full_path
  name       = %[2]q
}
`, parent, child)
}

// hclIterationMovable puts the child under whichever of two parents moveToSecond selects.
func hclIterationMovable(first, second, child string, moveToSecond bool) string {
	parent := "first"
	if moveToSecond {
		parent = "second"
	}
	return iterationSharedProjectHCL() + fmt.Sprintf(`
resource "betterado_iteration" "first" {
  project_id = data.betterado_project.shared.id
  name       = %[1]q
}

resource "betterado_iteration" "second" {
  project_id = data.betterado_project.shared.id
  name       = %[2]q
}

resource "betterado_iteration" "child" {
  project_id = data.betterado_project.shared.id
  path       = betterado_iteration.%[4]s.full_path
  name       = %[3]q
}
`, first, second, child, parent)
}

func iterationImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return rs.Primary.Attributes["project_id"] + rs.Primary.Attributes["full_path"], nil
	}
}

// TestAccIterationResource_basic creates a parent and a nested child iteration in the shared
// fixture project, reads them back from the API, re-plans, and imports the child.
func TestAccIterationResource_basic(t *testing.T) {
	parent := testutils.GenerateResourceName()
	child := testutils.GenerateResourceName()
	parentNode, childNode := "betterado_iteration.parent", "betterado_iteration.child"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIterationDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclIterationTree(parent, child),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(parentNode, "id"),
					resource.TestCheckResourceAttrSet(parentNode, "node_id"),
					resource.TestCheckResourceAttr(parentNode, "name", parent),
					resource.TestCheckResourceAttr(parentNode, "path", "/"),
					resource.TestCheckResourceAttr(parentNode, "full_path", "/"+parent),
					resource.TestCheckNoResourceAttr(parentNode, "start_date"),
					resource.TestCheckNoResourceAttr(parentNode, "finish_date"),
					resource.TestCheckResourceAttrSet(childNode, "id"),
					resource.TestCheckResourceAttrSet(childNode, "node_id"),
					resource.TestCheckResourceAttr(childNode, "name", child),
					resource.TestCheckResourceAttr(childNode, "path", "/"+parent),
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+parent+"/"+child),
					resource.TestCheckResourceAttrPair(childNode, "project_id", "data.betterado_project.shared", "id"),
					checkIterationLive(parentNode),
					checkIterationLive(childNode),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIterationTree(parent, child),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<project_id>/<iteration path>".
			{
				ResourceName:      childNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: iterationImportID(childNode),
			},
			{
				ResourceName:      parentNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: iterationImportID(parentNode),
			},
		},
	})
}

// TestAccIterationResource_renameAndMove renames an iteration, then moves it under another
// parent, then does both: each is an in-place update of the same node.
func TestAccIterationResource_renameAndMove(t *testing.T) {
	first := testutils.GenerateResourceName()
	second := testutils.GenerateResourceName()
	child := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	childNode := "betterado_iteration.child"
	var ident iterationIDRecorder
	update := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(childNode, plancheck.ResourceActionUpdate)},
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIterationDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclIterationMovable(first, second, child, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+first+"/"+child),
					ident.record(childNode),
					checkIterationLive(childNode),
				),
			},
			// Rename in place.
			{
				Config:           hclIterationMovable(first, second, renamed, false),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(childNode, "name", renamed),
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+first+"/"+renamed),
					ident.assertSame(childNode),
					checkIterationLive(childNode),
				),
			},
			{
				Config:             hclIterationMovable(first, second, renamed, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Move under the other parent.
			{
				Config:           hclIterationMovable(first, second, renamed, true),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(childNode, "path", "/"+second),
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+second+"/"+renamed),
					ident.assertSame(childNode),
					checkIterationLive(childNode),
				),
			},
			{
				Config:             hclIterationMovable(first, second, renamed, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Rename and move together.
			{
				Config:           hclIterationMovable(first, second, child, false),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(childNode, "full_path", "/"+first+"/"+child),
					ident.assertSame(childNode),
					checkIterationLive(childNode),
				),
			},
			{
				Config:             hclIterationMovable(first, second, child, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccIterationResource_validation rejects names and paths the API would reject,
// at plan time and without calling the API.
func TestAccIterationResource_validation(t *testing.T) {
	cfg := func(name, path string) string {
		return iterationSharedProjectHCL() + fmt.Sprintf(`
resource "betterado_iteration" "bad" {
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

// hclIterationDates is one iteration with the given dates; an empty date is left out.
func hclIterationDates(name, start, finish string) string {
	dates := ""
	if start != "" {
		dates += fmt.Sprintf("start_date  = %q\n  ", start)
	}
	if finish != "" {
		dates += fmt.Sprintf("finish_date = %q", finish)
	}
	return iterationSharedProjectHCL() + fmt.Sprintf(`
resource "betterado_iteration" "sprint" {
  project_id = data.betterado_project.shared.id
  name       = %[1]q
  %[2]s
}
`, name, dates)
}

// TestAccIterationResource_dates sets start and finish dates (not the defaults, which are
// none), changes them, clears one, and clears both, reading each state back from the API.
func TestAccIterationResource_dates(t *testing.T) {
	name := testutils.GenerateResourceName()
	node := "betterado_iteration.sprint"
	var ident iterationIDRecorder
	update := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(node, plancheck.ResourceActionUpdate)},
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIterationDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclIterationDates(name, "2026-03-02T00:00:00Z", "2026-03-13T00:00:00Z"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "start_date", "2026-03-02T00:00:00Z"),
					resource.TestCheckResourceAttr(node, "finish_date", "2026-03-13T00:00:00Z"),
					ident.record(node),
					checkIterationLive(node),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclIterationDates(name, "2026-03-02T00:00:00Z", "2026-03-13T00:00:00Z"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Change both dates in place.
			{
				Config:           hclIterationDates(name, "2026-03-09T00:00:00Z", "2026-03-27T00:00:00Z"),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "start_date", "2026-03-09T00:00:00Z"),
					resource.TestCheckResourceAttr(node, "finish_date", "2026-03-27T00:00:00Z"),
					ident.assertSame(node),
					checkIterationLive(node),
				),
			},
			{
				Config:             hclIterationDates(name, "2026-03-09T00:00:00Z", "2026-03-27T00:00:00Z"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import carries the dates.
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: iterationImportID(node),
			},
			// Remove both dates: the node loses them.
			{
				Config:           hclIterationDates(name, "", ""),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(node, "start_date"),
					resource.TestCheckNoResourceAttr(node, "finish_date"),
					ident.assertSame(node),
					checkIterationLive(node),
				),
			},
			{
				Config:             hclIterationDates(name, "", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccIterationResource_finishBeforeStart rejects a finish before the start, and dates that are not canonical UTC RFC 3339, at plan time.
func TestAccIterationResource_finishBeforeStart(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclIterationDates("ignored", "2026-03-13T00:00:00Z", "2026-03-02T00:00:00Z"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`before start_date`),
			},
			{
				Config:      hclIterationDates("ignored", "05/03/2026", ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`RFC 3339`),
			},
			{
				Config:      hclIterationDates("ignored", "2026-03-02T10:00:00+10:00", ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`in UTC`),
			},
		},
	})
}
