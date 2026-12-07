package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func TestAccIdentityGroupsDataSource(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_identity_groups.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclIdentityGroupsDataSourceConfig(projectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "groups.#"),
					resource.TestCheckResourceAttrSet(tfNode, "groups.0.descriptor"),
					resource.TestCheckResourceAttrSet(tfNode, "groups.0.subject_descriptor"),
				),
			},
		},
	})
}

func hclIdentityGroupsDataSourceConfig(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name               = "%[1]s"
  work_item_template = "Agile"
  version_control    = "Git"
  visibility         = "private"
  description        = "Managed by Terraform"
}

data "betterado_identity_groups" "test" {
  project_id = betterado_project.test.id
}
`, projectName)
}
