//go:build (all || resource_iteration) && !exclude_resource_iteration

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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// getIterationDirectClient builds an AggregatedClient from AZDO env vars.
// The provider the test harness starts runs in another process, so checks build their own client.
func getIterationDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// captureIterationEvidence performs a live API GET of the iteration classification node
// and persists the response as forge demo live-evidence. Best-effort: never fails the test.
func captureIterationEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		path := res.Primary.Attributes["path"]

		clients, err := getIterationDirectClient()
		if err != nil {
			return nil //nolint:nilerr
		}
		structureType := workitemtracking.TreeStructureGroupValues.Iterations
		node, err := clients.WorkItemTrackingClient.GetClassificationNode(context.Background(), workitemtracking.GetClassificationNodeArgs{
			Project:        &projectID,
			StructureGroup: &structureType,
			Path:           &path,
		})
		if err != nil || node == nil {
			return nil //nolint:nilerr
		}

		orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
		if len(orgURL) > 0 && orgURL[len(orgURL)-1] == '/' {
			orgURL = orgURL[:len(orgURL)-1]
		}
		url := fmt.Sprintf("%s/%s/_apis/wit/classificationnodes/iterations/%s?api-version=7.1",
			orgURL, SharedFixtureProjectName, path)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-iteration", url, node)
		return nil
	}
}

// hclIterationDataSource returns HCL that looks up the shared fixture project and reads
// its root iteration classification node. Uses a data source lookup to avoid creating a
// new project (the ADO org is at the 1000-project cap).
func hclIterationDataSource(fetchChildren bool) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

data "betterado_iteration" "root-iteration" {
  project_id     = data.betterado_project.shared.id
  fetch_children = %[2]t
}
`, SharedFixtureProjectName, fetchChildren)
}

func TestAccIterationDataSource_Read(t *testing.T) {
	tfNode := "data.betterado_iteration.root-iteration"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIterationDataSource(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "path"),
					resource.TestCheckResourceAttrSet(tfNode, "name"),
					resource.TestCheckResourceAttrSet(tfNode, "has_children"),
					resource.TestCheckResourceAttrSet(tfNode, "node_id"),
					resource.TestCheckResourceAttr(tfNode, "structure_type", "iteration"),
					resource.TestCheckResourceAttrSet(tfNode, "attributes.%"),
					resource.TestCheckResourceAttr(tfNode, "path", "/"),
					resource.TestCheckResourceAttr(tfNode, "depth", "1"),
					captureIterationEvidence(tfNode),
				),
			},
		},
	})
}

func TestAccIterationDataSource_ReadNoChildren(t *testing.T) {
	tfNode := "data.betterado_iteration.root-iteration"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIterationDataSource(false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "path"),
					resource.TestCheckResourceAttrSet(tfNode, "name"),
					resource.TestCheckResourceAttrSet(tfNode, "has_children"),
					resource.TestCheckResourceAttrSet(tfNode, "node_id"),
					resource.TestCheckResourceAttr(tfNode, "structure_type", "iteration"),
					resource.TestCheckResourceAttr(tfNode, "depth", "0"),
					resource.TestCheckResourceAttr(tfNode, "children.#", "0"),
				),
			},
		},
	})
}

// hclIterationDataSourceTree creates root > child > grand in the shared fixture project,
// with dates on the child and the grandchild, and reads them back through the data source.
// Every data source depends on the resources through the paths it reads.
func hclIterationDataSourceTree(root, child, grand string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

resource "betterado_iteration" "root" {
  project_id = data.betterado_project.shared.id
  name       = %[2]q
}

resource "betterado_iteration" "child" {
  project_id  = data.betterado_project.shared.id
  path        = betterado_iteration.root.full_path
  name        = %[3]q
  start_date  = "2026-04-06T00:00:00Z"
  finish_date = "2026-04-17T00:00:00Z"
}

resource "betterado_iteration" "grand" {
  project_id  = data.betterado_project.shared.id
  path        = betterado_iteration.child.full_path
  name        = %[4]q
  start_date  = "2026-04-08T00:00:00Z"
  finish_date = "2026-04-10T00:00:00Z"
}

# The child, one level deep (the default).
data "betterado_iteration" "subtree" {
  project_id = data.betterado_project.shared.id
  path       = betterado_iteration.grand.path
  depends_on = [betterado_iteration.grand]
}

# The root, two levels deep.
data "betterado_iteration" "deep" {
  project_id = data.betterado_project.shared.id
  path       = betterado_iteration.root.full_path
  depth      = 2
  depends_on = [betterado_iteration.grand]
}

# A nested path lookup of the leaf.
data "betterado_iteration" "leaf" {
  project_id = data.betterado_project.shared.id
  path       = betterado_iteration.grand.full_path
}
`, SharedFixtureProjectName, root, child, grand)
}

// TestAccIterationDataSource_Children creates a three-level subtree with the iteration
// resource and asserts the children list contents, the nested path lookup, the integer
// node ids, the dates in attributes and the depth argument.
func TestAccIterationDataSource_Children(t *testing.T) {
	root := testutils.GenerateResourceName()
	child := testutils.GenerateResourceName()
	grand := testutils.GenerateResourceName()
	one, deep, leaf := "data.betterado_iteration.subtree", "data.betterado_iteration.deep", "data.betterado_iteration.leaf"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIterationDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclIterationDataSourceTree(root, child, grand),
				Check: resource.ComposeTestCheckFunc(
					// Default depth: the direct children of the child iteration (the leaf).
					resource.TestCheckResourceAttr(one, "name", child),
					resource.TestCheckResourceAttr(one, "path", "/"+root+"/"+child),
					resource.TestCheckResourceAttr(one, "depth", "1"),
					resource.TestCheckResourceAttr(one, "has_children", "true"),
					resource.TestCheckResourceAttr(one, "structure_type", "iteration"),
					resource.TestCheckResourceAttrPair(one, "node_id", "betterado_iteration.child", "node_id"),
					resource.TestCheckResourceAttrPair(one, "id", "betterado_iteration.child", "id"),
					resource.TestCheckResourceAttr(one, "attributes.startDate", "2026-04-06T00:00:00Z"),
					resource.TestCheckResourceAttr(one, "attributes.finishDate", "2026-04-17T00:00:00Z"),
					resource.TestCheckResourceAttr(one, "children.#", "1"),
					resource.TestCheckResourceAttr(one, "children.0.name", grand),
					resource.TestCheckResourceAttr(one, "children.0.path", "/"+root+"/"+child+"/"+grand),
					resource.TestCheckResourceAttr(one, "children.0.has_children", "false"),
					resource.TestCheckResourceAttrPair(one, "children.0.node_id", "betterado_iteration.grand", "node_id"),
					resource.TestCheckResourceAttrPair(one, "children.0.id", "betterado_iteration.grand", "id"),
					resource.TestCheckResourceAttrPair(one, "children.0.project_id", "data.betterado_project.shared", "id"),
					resource.TestCheckResourceAttr(one, "children.0.attributes.startDate", "2026-04-08T00:00:00Z"),
					resource.TestCheckResourceAttr(one, "children.0.attributes.finishDate", "2026-04-10T00:00:00Z"),
					// Depth 2 from the root: the child and the grandchild, depth first.
					resource.TestCheckResourceAttr(deep, "depth", "2"),
					resource.TestCheckResourceAttr(deep, "attributes.%", "0"),
					resource.TestCheckResourceAttr(deep, "children.#", "2"),
					resource.TestCheckResourceAttr(deep, "children.0.name", child),
					resource.TestCheckResourceAttr(deep, "children.0.has_children", "true"),
					resource.TestCheckResourceAttrPair(deep, "children.0.node_id", "betterado_iteration.child", "node_id"),
					resource.TestCheckResourceAttr(deep, "children.0.attributes.startDate", "2026-04-06T00:00:00Z"),
					resource.TestCheckResourceAttr(deep, "children.1.name", grand),
					resource.TestCheckResourceAttr(deep, "children.1.path", "/"+root+"/"+child+"/"+grand),
					resource.TestCheckResourceAttrPair(deep, "children.1.node_id", "betterado_iteration.grand", "node_id"),
					// Nested path lookup of the leaf.
					resource.TestCheckResourceAttr(leaf, "name", grand),
					resource.TestCheckResourceAttr(leaf, "path", "/"+root+"/"+child+"/"+grand),
					resource.TestCheckResourceAttr(leaf, "has_children", "false"),
					resource.TestCheckResourceAttr(leaf, "children.#", "0"),
					resource.TestCheckResourceAttrPair(leaf, "node_id", "betterado_iteration.grand", "node_id"),
					resource.TestCheckResourceAttrPair(leaf, "id", "betterado_iteration.grand", "id"),
					resource.TestCheckResourceAttr(leaf, "attributes.startDate", "2026-04-08T00:00:00Z"),
					resource.TestCheckResourceAttr(leaf, "attributes.finishDate", "2026-04-10T00:00:00Z"),
				),
			},
		},
	})
}

// TestAccIterationDataSource_DepthConflictsWithFetchChildren rejects both arguments.
func TestAccIterationDataSource_DepthConflictsWithFetchChildren(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %q
}

data "betterado_iteration" "both" {
  project_id     = data.betterado_project.shared.id
  fetch_children = true
  depth          = 2
}
`, SharedFixtureProjectName),
				ExpectError: regexp.MustCompile(`(?s)depth.*fetch_children|fetch_children.*depth`),
			},
		},
	})
}
