//go:build (all || resource_area) && !exclude_resource_area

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

// getAreaDirectClient builds an AggregatedClient from AZDO env vars.
// The provider the test harness starts runs in another process, so checks build their own client.
func getAreaDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
}

// captureAreaEvidence performs a live API GET of the area classification node and
// persists the response as forge demo live-evidence. Best-effort: never fails the test.
func captureAreaEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		path := res.Primary.Attributes["path"]

		clients, err := getAreaDirectClient()
		if err != nil {
			return nil //nolint:nilerr
		}
		structureType := workitemtracking.TreeStructureGroupValues.Areas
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
		// Look up the project name from the shared fixture.
		url := fmt.Sprintf("%s/%s/_apis/wit/classificationnodes/areas/%s?api-version=7.1",
			orgURL, SharedFixtureProjectName, path)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-area", url, node)
		return nil
	}
}

// hclAreaDataSource returns HCL that looks up the shared fixture project and reads
// its root area classification node. Uses a data source lookup to avoid creating a
// new project (the ADO org is at the 1000-project cap).
func hclAreaDataSource(fetchChildren bool) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

data "betterado_area" "root-area" {
  project_id     = data.betterado_project.shared.id
  fetch_children = %[2]t
}
`, SharedFixtureProjectName, fetchChildren)
}

func TestAccAreaDataSource_Read(t *testing.T) {
	tfNode := "data.betterado_area.root-area"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclAreaDataSource(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "path"),
					resource.TestCheckResourceAttrSet(tfNode, "name"),
					resource.TestCheckResourceAttrSet(tfNode, "has_children"),
					resource.TestCheckResourceAttrSet(tfNode, "node_id"),
					resource.TestCheckResourceAttr(tfNode, "structure_type", "area"),
					resource.TestCheckResourceAttrSet(tfNode, "attributes.%"),
					resource.TestCheckResourceAttr(tfNode, "path", "/"),
					resource.TestCheckResourceAttr(tfNode, "depth", "1"),
					captureAreaEvidence(tfNode),
				),
			},
		},
	})
}

func TestAccAreaDataSource_ReadNoChildren(t *testing.T) {
	tfNode := "data.betterado_area.root-area"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclAreaDataSource(false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "path"),
					resource.TestCheckResourceAttrSet(tfNode, "name"),
					resource.TestCheckResourceAttrSet(tfNode, "has_children"),
					resource.TestCheckResourceAttrSet(tfNode, "node_id"),
					resource.TestCheckResourceAttr(tfNode, "structure_type", "area"),
					resource.TestCheckResourceAttr(tfNode, "depth", "0"),
					resource.TestCheckResourceAttr(tfNode, "children.#", "0"),
				),
			},
		},
	})
}

// hclAreaDataSourceTree creates root > child > grand in the shared fixture project
// and reads the root and a nested path back through the data source. Every data
// source depends on the resources through the paths it reads.
func hclAreaDataSourceTree(root, child, grand string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

resource "betterado_area" "root" {
  project_id = data.betterado_project.shared.id
  name       = %[2]q
}

resource "betterado_area" "child" {
  project_id = data.betterado_project.shared.id
  path       = betterado_area.root.full_path
  name       = %[3]q
}

resource "betterado_area" "grand" {
  project_id = data.betterado_project.shared.id
  path       = betterado_area.child.full_path
  name       = %[4]q
}

# The root of the subtree, one level deep (the default).
data "betterado_area" "subtree" {
  project_id = data.betterado_project.shared.id
  path       = betterado_area.grand.path
  depends_on = [betterado_area.grand]
}

# The same subtree, two levels deep.
data "betterado_area" "deep" {
  project_id = data.betterado_project.shared.id
  path       = betterado_area.root.full_path
  depth      = 2
  depends_on = [betterado_area.grand]
}

# A nested path lookup of the leaf.
data "betterado_area" "leaf" {
  project_id = data.betterado_project.shared.id
  path       = betterado_area.grand.full_path
}
`, SharedFixtureProjectName, root, child, grand)
}

// TestAccAreaDataSource_Children creates a three-level subtree with the area
// resource and asserts the children list contents, the nested path lookup, the
// integer node ids and the depth argument.
func TestAccAreaDataSource_Children(t *testing.T) {
	root := testutils.GenerateResourceName()
	child := testutils.GenerateResourceName()
	grand := testutils.GenerateResourceName()
	one, deep, leaf := "data.betterado_area.subtree", "data.betterado_area.deep", "data.betterado_area.leaf"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAreaDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclAreaDataSourceTree(root, child, grand),
				Check: resource.ComposeTestCheckFunc(
					// Default depth: the direct children of the child area (the leaf).
					resource.TestCheckResourceAttr(one, "name", child),
					resource.TestCheckResourceAttr(one, "path", "/"+root+"/"+child),
					resource.TestCheckResourceAttr(one, "depth", "1"),
					resource.TestCheckResourceAttr(one, "has_children", "true"),
					resource.TestCheckResourceAttr(one, "structure_type", "area"),
					resource.TestCheckResourceAttrPair(one, "node_id", "betterado_area.child", "node_id"),
					resource.TestCheckResourceAttrPair(one, "id", "betterado_area.child", "id"),
					resource.TestCheckResourceAttr(one, "children.#", "1"),
					resource.TestCheckResourceAttr(one, "children.0.name", grand),
					resource.TestCheckResourceAttr(one, "children.0.path", "/"+root+"/"+child+"/"+grand),
					resource.TestCheckResourceAttr(one, "children.0.has_children", "false"),
					resource.TestCheckResourceAttrPair(one, "children.0.node_id", "betterado_area.grand", "node_id"),
					resource.TestCheckResourceAttrPair(one, "children.0.id", "betterado_area.grand", "id"),
					resource.TestCheckResourceAttrPair(one, "children.0.project_id", "data.betterado_project.shared", "id"),
					resource.TestCheckResourceAttr(one, "children.0.attributes.%", "0"),
					// Depth 2 from the root: the child and the grandchild, depth first.
					resource.TestCheckResourceAttr(deep, "depth", "2"),
					resource.TestCheckResourceAttr(deep, "children.#", "2"),
					resource.TestCheckResourceAttr(deep, "children.0.name", child),
					resource.TestCheckResourceAttr(deep, "children.0.has_children", "true"),
					resource.TestCheckResourceAttrPair(deep, "children.0.node_id", "betterado_area.child", "node_id"),
					resource.TestCheckResourceAttr(deep, "children.1.name", grand),
					resource.TestCheckResourceAttr(deep, "children.1.path", "/"+root+"/"+child+"/"+grand),
					resource.TestCheckResourceAttrPair(deep, "children.1.node_id", "betterado_area.grand", "node_id"),
					// Nested path lookup of the leaf.
					resource.TestCheckResourceAttr(leaf, "name", grand),
					resource.TestCheckResourceAttr(leaf, "path", "/"+root+"/"+child+"/"+grand),
					resource.TestCheckResourceAttr(leaf, "has_children", "false"),
					resource.TestCheckResourceAttr(leaf, "children.#", "0"),
					resource.TestCheckResourceAttrPair(leaf, "node_id", "betterado_area.grand", "node_id"),
					resource.TestCheckResourceAttrPair(leaf, "id", "betterado_area.grand", "id"),
					resource.TestCheckResourceAttr(leaf, "attributes.%", "0"),
				),
			},
		},
	})
}

// TestAccAreaDataSource_DepthConflictsWithFetchChildren rejects both arguments.
func TestAccAreaDataSource_DepthConflictsWithFetchChildren(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %q
}

data "betterado_area" "both" {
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
