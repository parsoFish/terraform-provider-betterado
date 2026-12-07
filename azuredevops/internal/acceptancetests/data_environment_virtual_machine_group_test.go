//go:build (all || data_environment_virtual_machine_group) && !exclude_data_environment_virtual_machine_group

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataEnvironmentVirtualMachineGroup_basic looks a group up by id and by
// name and compares every attribute with the resource that created it.
func TestAccDataEnvironmentVirtualMachineGroup_basic(t *testing.T) {
	envName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	byID := "data.betterado_environment_virtual_machine_group.by_id"
	byName := "data.betterado_environment_virtual_machine_group.by_name"
	res := "betterado_environment_virtual_machine_group.test"

	config := hclDataEnvironmentVirtualMachineGroup(envName, groupName)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentVirtualMachineGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", res, "id"),
					resource.TestCheckResourceAttrPair(byID, "group_id", res, "id"),
					resource.TestCheckResourceAttr(byID, "name", groupName),
					resource.TestCheckResourceAttrPair(byID, "pool_id", res, "pool_id"),
					resource.TestCheckResourceAttr(byID, "virtual_machines.#", "0"),
					resource.TestCheckResourceAttrPair(byName, "id", res, "id"),
					resource.TestCheckResourceAttrPair(byName, "group_id", res, "id"),
					resource.TestCheckResourceAttr(byName, "name", groupName),
					resource.TestCheckResourceAttrPair(byName, "pool_id", res, "pool_id"),
					resource.TestCheckResourceAttr(byName, "virtual_machines.#", "0"),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataEnvironmentVirtualMachineGroup_notFound asks for a group that does
// not exist, by name and by id.
func TestAccDataEnvironmentVirtualMachineGroup_notFound(t *testing.T) {
	envName := testutils.GenerateResourceName()
	missing := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataEnvironmentVirtualMachineGroupMissing(envName, `name = "`+missing+`"`),
				ExpectError: regexp.MustCompile(`has\s+no\s+virtual\s+machine\s+group\s+named`),
			},
			{
				Config:      hclDataEnvironmentVirtualMachineGroupMissing(envName, `group_id = 2147000000`),
				ExpectError: regexp.MustCompile(`has\s+no\s+virtual\s+machine\s+group\s+with\s+id`),
			},
		},
	})
}

func hclDataEnvironmentVirtualMachineGroup(envName, groupName string) string {
	return hclEnvironmentVirtualMachineGroup(envName, groupName) + `
data "betterado_environment_virtual_machine_group" "by_id" {
  project_id     = betterado_environment_virtual_machine_group.test.project_id
  environment_id = betterado_environment_virtual_machine_group.test.environment_id
  group_id       = betterado_environment_virtual_machine_group.test.id
}

data "betterado_environment_virtual_machine_group" "by_name" {
  project_id     = betterado_environment_virtual_machine_group.test.project_id
  environment_id = betterado_environment_virtual_machine_group.test.environment_id
  name           = betterado_environment_virtual_machine_group.test.name
}
`
}

func hclDataEnvironmentVirtualMachineGroupMissing(envName, selector string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[3]q
}

resource "betterado_environment" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

data "betterado_environment_virtual_machine_group" "test" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
  %[2]s
}
`, envName, selector, SharedFixtureProjectName)
}
