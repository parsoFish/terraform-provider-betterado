//go:build (all || resource_environment_resource_virtual_machine) && !exclude_resource_environment_resource_virtual_machine

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/environmentvm"
)

// environmentVMTestAgentVersion is an agent version the service accepts
// (major.minor.patch, at least 2.102.0).
const environmentVMTestAgentVersion = "2.220.0"

// TestAccEnvironmentResourceVirtualMachine_basic registers a virtual machine
// resource, checks every attribute by read-back, changes its tags in place,
// imports it and destroys it.
func TestAccEnvironmentResourceVirtualMachine_basic(t *testing.T) {
	envName := testutils.GenerateResourceName()
	machineName := testutils.GenerateResourceName()
	tf := "betterado_environment_resource_virtual_machine.test"
	var machineID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentResourceVirtualMachineDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclEnvironmentResourceVirtualMachine(envName, machineName, `["web", "prod"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "name", machineName),
					resource.TestCheckResourceAttrPair(tf, "project_id", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttrPair(tf, "environment_id", "betterado_environment.test", "id"),
					resource.TestCheckResourceAttr(tf, "agent_version", environmentVMTestAgentVersion),
					resource.TestCheckResourceAttr(tf, "agent_name", machineName),
					resource.TestCheckResourceAttr(tf, "agent_os_description", "Linux acceptance test"),
					resource.TestCheckResourceAttrSet(tf, "agent_id"),
					resource.TestCheckResourceAttrSet(tf, "pool_id"),
					resource.TestCheckResourceAttr(tf, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(tf, "tags.*", "web"),
					resource.TestCheckTypeSetElemAttr(tf, "tags.*", "prod"),
					checkEnvironmentResourceVirtualMachineLive(tf, machineName, []string{"prod", "web"}),
					func(s *terraform.State) error {
						machineID = s.RootModule().Resources[tf].Primary.ID
						return nil
					},
				),
			},
			{
				Config:             hclEnvironmentResourceVirtualMachine(envName, machineName, `["web", "prod"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Tags are the only argument updated in place.
			{
				Config: hclEnvironmentResourceVirtualMachine(envName, machineName, `["db"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "tags.#", "1"),
					resource.TestCheckTypeSetElemAttr(tf, "tags.*", "db"),
					checkEnvironmentResourceVirtualMachineLive(tf, machineName, []string{"db"}),
					func(s *terraform.State) error {
						if got := s.RootModule().Resources[tf].Primary.ID; got != machineID {
							return fmt.Errorf("a tag change must not replace the machine: id %s became %s", machineID, got)
						}
						return nil
					},
				),
			},
			{
				Config:             hclEnvironmentResourceVirtualMachine(envName, machineName, `["db"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Clearing the tags clears them on the service.
			{
				Config: hclEnvironmentResourceVirtualMachine(envName, machineName, `[]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "tags.#", "0"),
					checkEnvironmentResourceVirtualMachineLive(tf, machineName, nil),
				),
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: environmentVirtualMachineGroupImportID(tf),
			},
		},
	})
}

// environmentResourceVirtualMachineKey reads project, environment and machine ids from a resource in state.
func environmentResourceVirtualMachineKey(rs *terraform.ResourceState) (project string, environmentID, machineID int, err error) {
	return environmentVirtualMachineGroupKey(rs)
}

// checkEnvironmentResourceVirtualMachineLive reads the machine from the API,
// checks name, tags and agent, and captures the response as live evidence.
func checkEnvironmentResourceVirtualMachineLive(tfNode, wantName string, wantTags []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		project, environmentID, machineID, err := environmentResourceVirtualMachineKey(rs)
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		machine, err := clients.EnvironmentVMClient.GetVirtualMachineResource(context.Background(), project, environmentID, machineID)
		if err != nil {
			return fmt.Errorf("reading machine %d: %w", machineID, err)
		}
		if machine.Name == nil || *machine.Name != wantName {
			return fmt.Errorf("machine %d has name %v, want %s", machineID, machine.Name, wantName)
		}
		var gotTags []string
		if machine.Tags != nil {
			gotTags = *machine.Tags
		}
		if len(gotTags) != len(wantTags) {
			return fmt.Errorf("machine %d has tags %v, want %v", machineID, gotTags, wantTags)
		}
		for _, want := range wantTags {
			found := false
			for _, got := range gotTags {
				found = found || got == want
			}
			if !found {
				return fmt.Errorf("machine %d has tags %v, want %v", machineID, gotTags, wantTags)
			}
		}
		if machine.Agent == nil || machine.Agent.Id == nil || strconv.Itoa(*machine.Agent.Id) != rs.Primary.Attributes["agent_id"] {
			return fmt.Errorf("machine %d has agent %+v, state has agent_id %s", machineID, machine.Agent, rs.Primary.Attributes["agent_id"])
		}
		pool, err := clients.EnvironmentVMClient.GetVirtualMachinePool(context.Background(), project, environmentID)
		if err != nil {
			return fmt.Errorf("reading the pool of environment %d: %w", environmentID, err)
		}
		if pool.Id == nil || strconv.Itoa(*pool.Id) != rs.Primary.Attributes["pool_id"] {
			return fmt.Errorf("environment %d has pool %v, state has pool_id %s", environmentID, pool.Id, rs.Primary.Attributes["pool_id"])
		}
		url := fmt.Sprintf("%s/%s/_apis/pipelines/environments/%d/providers/virtualmachines?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), project, environmentID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-environment-resource-virtual-machine", url, machine)
		return nil
	}
}

// checkEnvironmentResourceVirtualMachineDestroyed verifies every machine in state is gone.
func checkEnvironmentResourceVirtualMachineDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_environment_resource_virtual_machine" {
			continue
		}
		project, environmentID, machineID, err := environmentResourceVirtualMachineKey(rs)
		if err != nil {
			return err
		}
		err = testutils.EventuallyGone(func() error {
			_, getErr := clients.EnvironmentVMClient.GetVirtualMachineResource(context.Background(), project, environmentID, machineID)
			if getErr == nil {
				return fmt.Errorf("virtual machine resource %d should not exist", machineID)
			}
			if !environmentvm.IsNotFound(getErr) {
				return fmt.Errorf("unexpected error looking up machine %d: %w", machineID, getErr)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func hclEnvironmentResourceVirtualMachine(envName, machineName, tags string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[4]q
}

resource "betterado_environment" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

resource "betterado_environment_resource_virtual_machine" "test" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
  name           = %[2]q
  agent_version  = %[5]q

  agent_os_description = "Linux acceptance test"
  tags                 = %[3]s
}
`, envName, machineName, tags, SharedFixtureProjectName, environmentVMTestAgentVersion)
}
