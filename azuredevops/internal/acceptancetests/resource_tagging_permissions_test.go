package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/datahelper"
)

func TestAccTaggingPermissions_SetPermissions(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	config := hclTaggingPermissions(projectName, map[string]map[string]string{
		"root": {
			"Enumerate": "Deny",
			"Create":    "NotSet",
			"Update":    "Deny",
			"Delete":    "Deny",
		},
	})
	tfNodeRoot := "betterado_tagging_permissions.acctest"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProjectDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckProjectExists(projectName),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckNoResourceAttr(tfNodeRoot, "path"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "4"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Enumerate", "deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Create", "notset"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Update", "deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Delete", "deny"),
				),
			},
		},
	})
}

func TestAccTaggingPermissions_UpdatePermissions(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	config1 := hclTaggingPermissions(projectName, map[string]map[string]string{
		"root": {
			"Enumerate": "Allow",
			"Create":    "NotSet",
			"Update":    "Deny",
			"Delete":    "Deny",
		},
	})
	config2 := hclTaggingPermissions(projectName, map[string]map[string]string{
		"root": {
			"Enumerate": "Deny",
			"Create":    "Deny",
			"Update":    "NotSet",
			"Delete":    "Allow",
		},
	})
	tfNodeRoot := "betterado_tagging_permissions.acctest"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProjectDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckProjectExists(projectName),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckNoResourceAttr(tfNodeRoot, "path"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckNoResourceAttr(tfNodeRoot, "path"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "4"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Enumerate", "allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Create", "notset"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Update", "deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Delete", "deny"),
				),
			},
			{
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckProjectExists(projectName),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckNoResourceAttr(tfNodeRoot, "path"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "4"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Enumerate", "deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Create", "deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Update", "notset"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.Delete", "allow"),
				),
			},
		},
	})
}

func hclTaggingPermissions(projectName string, permissions map[string]map[string]string) string {
	rootPermissions := datahelper.JoinMap(permissions["root"], "=", "\n")

	return fmt.Sprintf(`
%s

data "betterado_group" "tf-project-readers" {
  project_id = betterado_project.project.id
  name       = "Readers"
}

resource "betterado_tagging_permissions" "acctest" {
  project_id = betterado_project.project.id
  principal  = data.betterado_group.tf-project-readers.id
  permissions = {
		%s
  }
}
`, testutils.HclProjectResource(projectName), rootPermissions)
}
