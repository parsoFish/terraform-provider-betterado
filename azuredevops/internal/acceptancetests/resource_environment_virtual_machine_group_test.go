//go:build (all || resource_environment_virtual_machine_group) && !exclude_resource_environment_virtual_machine_group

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

// TestAccEnvironmentVirtualMachineGroup_basic creates a virtual machine group in
// a fresh environment, checks it by read-back, re-plans, imports it, replaces
// it under a new name (the service cannot rename a group) and destroys it.
func TestAccEnvironmentVirtualMachineGroup_basic(t *testing.T) {
	envName := testutils.GenerateResourceName()
	groupName := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	tf := "betterado_environment_virtual_machine_group.test"
	var firstID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkEnvironmentVirtualMachineGroupDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclEnvironmentVirtualMachineGroup(envName, groupName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "name", groupName),
					resource.TestCheckResourceAttrPair(tf, "project_id", "data.betterado_project.fixture", "id"),
					resource.TestCheckResourceAttrPair(tf, "environment_id", "betterado_environment.test", "id"),
					resource.TestCheckResourceAttrSet(tf, "pool_id"),
					resource.TestCheckResourceAttr(tf, "virtual_machines.#", "0"),
					checkEnvironmentVirtualMachineGroupLive(tf, groupName),
					func(s *terraform.State) error {
						firstID = s.RootModule().Resources[tf].Primary.ID
						return nil
					},
				),
			},
			{
				Config:             hclEnvironmentVirtualMachineGroup(envName, groupName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: environmentVirtualMachineGroupImportID(tf),
			},
			{
				Config: hclEnvironmentVirtualMachineGroup(envName, renamed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tf, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", renamed),
					checkEnvironmentVirtualMachineGroupLive(tf, renamed),
					func(s *terraform.State) error {
						if s.RootModule().Resources[tf].Primary.ID == firstID {
							return fmt.Errorf("a renamed group must be a new group, id %s was kept", firstID)
						}
						return nil
					},
				),
			},
			{
				Config:             hclEnvironmentVirtualMachineGroup(envName, renamed),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// environmentVirtualMachineGroupImportID builds <project_id>/<environment_id>/<group_id>.
func environmentVirtualMachineGroupImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		return strings.Join([]string{rs.Primary.Attributes["project_id"], rs.Primary.Attributes["environment_id"], rs.Primary.ID}, "/"), nil
	}
}

// environmentVirtualMachineGroupKey reads project, environment and group ids from a resource in state.
func environmentVirtualMachineGroupKey(rs *terraform.ResourceState) (project string, environmentID, groupID int, err error) {
	project = rs.Primary.Attributes["project_id"]
	if environmentID, err = strconv.Atoi(rs.Primary.Attributes["environment_id"]); err != nil {
		return "", 0, 0, fmt.Errorf("environment_id %q: %w", rs.Primary.Attributes["environment_id"], err)
	}
	if groupID, err = strconv.Atoi(rs.Primary.ID); err != nil {
		return "", 0, 0, fmt.Errorf("group id %q: %w", rs.Primary.ID, err)
	}
	return project, environmentID, groupID, nil
}

// checkEnvironmentVirtualMachineGroupLive reads the group from the API and
// checks its name and pool, then captures the response as live evidence.
func checkEnvironmentVirtualMachineGroupLive(tfNode, wantName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		project, environmentID, groupID, err := environmentVirtualMachineGroupKey(rs)
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		group, err := clients.EnvironmentVMClient.GetVirtualMachineGroup(context.Background(), project, environmentID, groupID)
		if err != nil {
			return fmt.Errorf("reading group %d: %w", groupID, err)
		}
		if group.Name == nil || *group.Name != wantName {
			return fmt.Errorf("group %d has name %v, want %s", groupID, group.Name, wantName)
		}
		if group.PoolId == nil || strconv.Itoa(*group.PoolId) != rs.Primary.Attributes["pool_id"] {
			return fmt.Errorf("group %d has pool %v, state has %s", groupID, group.PoolId, rs.Primary.Attributes["pool_id"])
		}
		url := fmt.Sprintf("%s/%s/_apis/pipelines/environments/%d/providers/virtualmachinegroups/%d?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), project, environmentID, groupID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-environment-virtual-machine-group", url, group)
		return nil
	}
}

// checkEnvironmentVirtualMachineGroupDestroyed verifies every group in state is gone.
func checkEnvironmentVirtualMachineGroupDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_environment_virtual_machine_group" {
			continue
		}
		project, environmentID, groupID, err := environmentVirtualMachineGroupKey(rs)
		if err != nil {
			return err
		}
		err = testutils.EventuallyGone(func() error {
			_, getErr := clients.EnvironmentVMClient.GetVirtualMachineGroup(context.Background(), project, environmentID, groupID)
			if getErr == nil {
				return fmt.Errorf("virtual machine group %d should not exist", groupID)
			}
			if !environmentvm.IsNotFound(getErr) {
				return fmt.Errorf("unexpected error looking up group %d: %w", groupID, getErr)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func hclEnvironmentVirtualMachineGroup(envName, groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[3]q
}

resource "betterado_environment" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

resource "betterado_environment_virtual_machine_group" "test" {
  project_id     = data.betterado_project.fixture.id
  environment_id = betterado_environment.test.id
  name           = %[2]q
}
`, envName, groupName, SharedFixtureProjectName)
}
