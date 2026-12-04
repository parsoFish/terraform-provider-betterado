//go:build (all || data_classification_nodes) && !exclude_data_classification_nodes

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// classificationNodesAccStructureTypes lists the structure_type of every node of a data source.
func classificationNodesAccStructureTypes(s *terraform.State, node string) ([]string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("data source %s not found in state", node)
	}
	var out []string
	for k, v := range res.Primary.Attributes {
		if strings.HasPrefix(k, "nodes.") && strings.HasSuffix(k, ".structure_type") {
			out = append(out, v)
		}
	}
	return out, nil
}

// TestAccClassificationNodesDataSource_basic reads the root nodes of the shared
// fixture project, then reads one of them again by its integer ID.
func TestAccClassificationNodesDataSource_basic(t *testing.T) {
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

data "betterado_classification_nodes" "roots" {
  project_id = data.betterado_project.project.id
  depth      = 1
}

data "betterado_classification_nodes" "by_id" {
  project_id = data.betterado_project.project.id
  ids        = [data.betterado_classification_nodes.roots.nodes[0].id]
}

data "betterado_classification_nodes" "omit_unknown" {
  project_id   = data.betterado_project.project.id
  ids          = [data.betterado_classification_nodes.roots.nodes[0].id, 2147000000]
  error_policy = "omit"
}
`, SharedFixtureProjectName)
	roots, byID, omit := "data.betterado_classification_nodes.roots", "data.betterado_classification_nodes.by_id", "data.betterado_classification_nodes.omit_unknown"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(roots, "id", "data.betterado_project.project", "id"),
					func(s *terraform.State) error {
						types, err := classificationNodesAccStructureTypes(s, roots)
						if err != nil {
							return err
						}
						var area, iteration bool
						for _, typ := range types {
							area = area || typ == "area"
							iteration = iteration || typ == "iteration"
						}
						if !area || !iteration {
							return fmt.Errorf("the root nodes must hold an area and an iteration node, got structure types %v", types)
						}
						return nil
					},
					resource.TestCheckResourceAttrSet(roots, "nodes.0.id"),
					resource.TestMatchResourceAttr(roots, "nodes.0.identifier", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(roots, "nodes.0.path", "/"),
					resource.TestCheckResourceAttrSet(roots, "nodes.0.name"),
					resource.TestCheckResourceAttrSet(roots, "nodes.0.has_children"),
					// A node read by its integer id is the same node.
					resource.TestCheckResourceAttr(byID, "nodes.#", "1"),
					resource.TestCheckResourceAttrPair(byID, "nodes.0.id", roots, "nodes.0.id"),
					resource.TestCheckResourceAttrPair(byID, "nodes.0.identifier", roots, "nodes.0.identifier"),
					resource.TestCheckResourceAttrPair(byID, "nodes.0.structure_type", roots, "nodes.0.structure_type"),
					// error_policy = omit skips an id the project does not have.
					resource.TestCheckResourceAttr(omit, "nodes.#", "1"),
					resource.TestCheckResourceAttrPair(omit, "nodes.0.id", roots, "nodes.0.id"),
					func(s *terraform.State) error {
						res := s.RootModule().Resources[roots]
						url := fmt.Sprintf("%s/%s/_apis/wit/classificationnodes?$depth=1&api-version=7.1-preview.2", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), res.Primary.Attributes["project_id"])
						_ = testutils.CaptureLiveEvidence("acceptance-data-classification_nodes", url, res.Primary.Attributes)
						return nil
					},
				),
			},
		},
	})
}

// TestAccClassificationNodesDataSource_unknownIDFails: an id the project does not have is an error by default.
func TestAccClassificationNodesDataSource_unknownIDFails(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%s"
}

data "betterado_classification_nodes" "missing" {
  project_id = data.betterado_project.project.id
  ids        = [2147000000]
}
`, SharedFixtureProjectName),
				ExpectError: regexp.MustCompile(`Error reading classification nodes`),
			},
		},
	})
}
