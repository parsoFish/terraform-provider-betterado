//go:build (all || data_build_definition_permissions) && !exclude_data_build_definition_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const buildDefinitionPermissionsDataNode = "data.betterado_build_definition_permissions.permissions"

// TestAccBuildDefinitionPermissionsDataSource_basic reads back what the resource
// set, plus the inheritance flag and the inherited and effective permissions.
func TestAccBuildDefinitionPermissionsDataSource_basic(t *testing.T) {
	definitionName := testutils.GenerateResourceName()
	config := hclBuildDefinitionPermissionsConfig(definitionName, `\`, nil, map[string]string{
		"ViewBuilds":   "allow",
		"DeleteBuilds": "deny",
	}) + `
data "betterado_build_definition_permissions" "permissions" {
  project_id          = data.betterado_project.project.id
  build_definition_id = betterado_build_definition.build.id
  principal           = data.betterado_group.readers.id

  depends_on = [betterado_build_definition_permissions.permissions]
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(buildDefinitionPermissionsDataNode, "id", buildDefinitionPermissionsNode, "id"),
					resource.TestCheckResourceAttrPair(buildDefinitionPermissionsDataNode, "project_id", buildDefinitionPermissionsNode, "project_id"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsDataNode, "permissions.ViewBuilds", "allow"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsDataNode, "permissions.DeleteBuilds", "deny"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsDataNode, "permissions.EditBuildQuality", "notset"),
					resource.TestCheckResourceAttrPair(buildDefinitionPermissionsDataNode, "inherit_permissions", buildDefinitionPermissionsNode, "inherit_permissions"),
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsDataNode, "effective_permissions.%"),
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsDataNode, "inherited_permissions.%"),
					resource.TestCheckResourceAttrPair(buildDefinitionPermissionsDataNode, "effective_permissions.ViewBuilds", buildDefinitionPermissionsNode, "effective_permissions.ViewBuilds"),
					resource.TestCheckResourceAttrPair(buildDefinitionPermissionsDataNode, "inherited_permissions.ViewBuilds", buildDefinitionPermissionsNode, "inherited_permissions.ViewBuilds"),
					checkBuildDefinitionPermissionsDataMatchesTheService,
				),
			},
		},
	})
}

// checkBuildDefinitionPermissionsDataMatchesTheService compares the data source with a
// direct read of the ACE.
func checkBuildDefinitionPermissionsDataMatchesTheService(s *terraform.State) error {
	details, _, err := buildDefinitionPermissionsLiveACE(s, buildDefinitionPermissionsNode)
	if err != nil {
		return err
	}
	attrs := s.RootModule().Resources[buildDefinitionPermissionsDataNode].Primary.Attributes
	for name, want := range details.Explicit {
		if got := attrs["permissions."+string(name)]; got != string(want) {
			return fmt.Errorf("data source permissions.%s is %q, the service reports %q", name, got, want)
		}
	}
	return nil
}
