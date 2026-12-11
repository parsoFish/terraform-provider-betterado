//go:build (all || data_tfvc_branches) && !exclude_data_tfvc_branches

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The shared fixture project uses Git version control, so it has no TFVC
// branch: the lookups answer 200 with an empty list, which proves the route,
// the project scoping and the empty-result handling without a TFVC project.
func TestAccTfvcBranchesDataSource_gitProjectHasNone(t *testing.T) {
	byProject := "data.betterado_tfvc_branches.by_project"
	byScope := "data.betterado_tfvc_branches.by_scope"
	everything := "data.betterado_tfvc_branches.everything"
	config := fmt.Sprintf(`
data "betterado_project" "project" {
  name = %q
}

data "betterado_tfvc_branches" "by_project" {
  project_id       = data.betterado_project.project.id
  include_parent   = true
  include_children = true
  include_deleted  = true
}

data "betterado_tfvc_branches" "by_scope" {
  project_id = data.betterado_project.project.name
  scope_path = "$/"
}

data "betterado_tfvc_branches" "everything" {}
`, SharedFixtureProjectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byProject, "id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttr(byProject, "branches.#", "0"),
					resource.TestCheckResourceAttr(byScope, "id", SharedFixtureProjectName+":$/"),
					resource.TestCheckResourceAttr(byScope, "branches.#", "0"),
					resource.TestCheckResourceAttr(everything, "id", "all"),
					resource.TestCheckResourceAttrSet(everything, "branches.#"),
				),
			},
		},
	})
}
