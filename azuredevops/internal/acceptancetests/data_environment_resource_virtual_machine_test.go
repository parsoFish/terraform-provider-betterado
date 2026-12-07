//go:build (all || data_environment_resource_virtual_machine) && !exclude_data_environment_resource_virtual_machine

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccDataEnvironmentResourceVirtualMachine_basic looks a machine up by id
// and by name and compares every attribute with the resource that registered it.
func TestAccDataEnvironmentResourceVirtualMachine_basic(t *testing.T) {
	envName := testutils.GenerateResourceName()
	machineName := testutils.GenerateResourceName()
	byID := "data.betterado_environment_resource_virtual_machine.by_id"
	byName := "data.betterado_environment_resource_virtual_machine.by_name"
	res := "betterado_environment_resource_virtual_machine.test"

	config := hclEnvironmentResourceVirtualMachine(envName, machineName, `["web"]`) + `
data "betterado_environment_resource_virtual_machine" "by_id" {
  project_id     = betterado_environment_resource_virtual_machine.test.project_id
  environment_id = betterado_environment_resource_virtual_machine.test.environment_id
  resource_id    = betterado_environment_resource_virtual_machine.test.id
}

data "betterado_environment_resource_virtual_machine" "by_name" {
  project_id     = betterado_environment_resource_virtual_machine.test.project_id
  environment_id = betterado_environment_resource_virtual_machine.test.environment_id
  name           = betterado_environment_resource_virtual_machine.test.name
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentResourceVirtualMachineDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(byID, "id", res, "id"),
					resource.TestCheckResourceAttrPair(byID, "resource_id", res, "id"),
					resource.TestCheckResourceAttr(byID, "name", machineName),
					resource.TestCheckResourceAttrPair(byID, "agent_id", res, "agent_id"),
					resource.TestCheckResourceAttrPair(byID, "agent_name", res, "agent_name"),
					resource.TestCheckResourceAttr(byID, "agent_version", environmentVMTestAgentVersion),
					resource.TestCheckResourceAttrPair(byID, "pool_id", res, "pool_id"),
					resource.TestCheckResourceAttr(byID, "tags.#", "1"),
					resource.TestCheckTypeSetElemAttr(byID, "tags.*", "web"),
					resource.TestCheckResourceAttrPair(byName, "id", res, "id"),
					resource.TestCheckResourceAttrPair(byName, "resource_id", res, "id"),
					resource.TestCheckResourceAttr(byName, "name", machineName),
					resource.TestCheckResourceAttrPair(byName, "agent_id", res, "agent_id"),
					resource.TestCheckResourceAttrPair(byName, "pool_id", res, "pool_id"),
					resource.TestCheckResourceAttr(byName, "tags.#", "1"),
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

// TestAccDataEnvironmentResourceVirtualMachine_notFound asks an environment
// without machines for one, by name and by id.
func TestAccDataEnvironmentResourceVirtualMachine_notFound(t *testing.T) {
	envName := testutils.GenerateResourceName()
	missing := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclDataEnvironmentResourceVirtualMachineMissing(envName, `name = "`+missing+`"`),
				ExpectError: regexp.MustCompile(`has\s+no\s+virtual\s+machine\s+resource\s+named`),
			},
			{
				Config:      hclDataEnvironmentResourceVirtualMachineMissing(envName, `resource_id = 2147000000`),
				ExpectError: regexp.MustCompile(`has\s+no\s+virtual\s+machine\s+resource\s+with\s+id`),
			},
		},
	})
}

func hclDataEnvironmentResourceVirtualMachineMissing(envName, selector string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[3]q
}

resource "betterado_environment" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

data "betterado_environment_resource_virtual_machine" "test" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
  %[2]s
}
`, envName, selector, SharedFixtureProjectName)
}
