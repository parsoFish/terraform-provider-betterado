//go:build (all || resource_variable_group) && !exclude_resource_variable_group

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	scratchProjectTimeout  = 5 * time.Minute
	scratchProjectInterval = 3 * time.Second
	scratchProcessName     = "Agile"
)

// createScratchProject creates a throwaway project (named by GenerateResourceName,
// so live.sh cleanup <tag> can find it) straight through the SDK and queues its
// deletion when the test ends. betterado_project is not used so that this test
// does not depend on another resource's behaviour.
func createScratchProject(t *testing.T, clients *client.AggregatedClient) uuid.UUID {
	t.Helper()
	name := testutils.GenerateResourceName()

	processes, err := clients.CoreClient.GetProcesses(context.Background(), core.GetProcessesArgs{})
	if err != nil {
		t.Fatalf("listing processes: %v", err)
	}
	var processID string
	if processes != nil {
		for _, p := range *processes {
			if p.Name != nil && p.Id != nil && strings.EqualFold(*p.Name, scratchProcessName) {
				processID = p.Id.String()
			}
		}
	}
	if processID == "" {
		t.Fatalf("process template %q not found", scratchProcessName)
	}

	capabilities := map[string]map[string]string{
		"versioncontrol":  {"sourceControlType": string(core.SourceControlTypesValues.Git)},
		"processTemplate": {"templateTypeId": processID},
	}
	if _, err := clients.CoreClient.QueueCreateProject(context.Background(), core.QueueCreateProjectArgs{
		ProjectToCreate: &core.TeamProject{
			Name:         converter.String(name),
			Description:  converter.String("variable group sharing scratch project"),
			Visibility:   &core.ProjectVisibilityValues.Private,
			Capabilities: &capabilities,
		},
	}); err != nil {
		t.Fatalf("queueing project %s: %v", name, err)
	}

	var created *core.TeamProject
	deadline := time.Now().Add(scratchProjectTimeout)
	for time.Now().Before(deadline) {
		p, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{ProjectId: converter.String(name)})
		if err == nil && p != nil && p.Id != nil && p.State != nil && *p.State == core.ProjectStateValues.WellFormed {
			created = p
			break
		}
		time.Sleep(scratchProjectInterval)
	}
	if created == nil {
		t.Fatalf("project %s was not well formed within %s", name, scratchProjectTimeout)
	}

	t.Cleanup(func() {
		if _, err := clients.CoreClient.QueueDeleteProject(context.Background(), core.QueueDeleteProjectArgs{ProjectId: created.Id}); err != nil {
			t.Errorf("deleting scratch project %s: %v", name, err)
		}
	})
	return *created.Id
}

// sharingOptInEnv names the opt-in for the sharing test: the live organisation used for the
// campaign answers "Sharing of variable group is not allowed" to a share request, so the
// scenario can only run against an organisation where variable group sharing is permitted.
const sharingOptInEnv = "AZDO_TEST_VARIABLE_GROUP_SHARING"

// TestAccVariableGroup_updateKeepsSharedProjects verifies that updating a variable group that
// was shared to another project (outside Terraform) does not unshare it.
func TestAccVariableGroup_updateKeepsSharedProjects(t *testing.T) {
	if os.Getenv(sharingOptInEnv) == "" {
		t.Skipf("variable group sharing is not allowed in every organisation: %s not set", sharingOptInEnv)
	}

	vgName := testutils.GenerateResourceName()
	tfVarGroupNode := "betterado_variable_group.test"
	var sharedWith uuid.UUID

	checkSharedWith := func(want bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			res, ok := s.RootModule().Resources[tfVarGroupNode]
			if !ok {
				return fmt.Errorf("%s not found in the state", tfVarGroupNode)
			}
			clients, err := testutils.GetDirectClient()
			if err != nil {
				return err
			}
			groupID, err := strconv.Atoi(res.Primary.ID)
			if err != nil {
				return err
			}
			projectID := res.Primary.Attributes["project_id"]
			vg, err := clients.TaskAgentClient.GetVariableGroup(context.Background(), taskagent.GetVariableGroupArgs{GroupId: &groupID, Project: &projectID})
			if err != nil {
				return err
			}
			found := false
			if vg != nil && vg.VariableGroupProjectReferences != nil {
				for _, ref := range *vg.VariableGroupProjectReferences {
					if ref.ProjectReference != nil && ref.ProjectReference.Id != nil && *ref.ProjectReference.Id == sharedWith {
						found = true
					}
				}
			}
			if found != want {
				return fmt.Errorf("variable group %d shared with project %s = %t, expected %t", groupID, sharedWith, found, want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupDestroyedMux,
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupBasicFixture(vgName, false),
				Check: func(s *terraform.State) error {
					res, ok := s.RootModule().Resources[tfVarGroupNode]
					if !ok {
						return fmt.Errorf("%s not found in the state", tfVarGroupNode)
					}
					clients, err := testutils.GetDirectClient()
					if err != nil {
						return err
					}
					groupID, err := strconv.Atoi(res.Primary.ID)
					if err != nil {
						return err
					}
					sharedWith = createScratchProject(t, clients)
					return clients.TaskAgentClient.ShareVariableGroup(context.Background(), taskagent.ShareVariableGroupArgs{
						VariableGroupId: &groupID,
						VariableGroupProjectReferences: &[]taskagent.VariableGroupProjectReference{{
							Name:             converter.String(vgName),
							Description:      converter.String("test description"),
							ProjectReference: &taskagent.ProjectReference{Id: &sharedWith},
						}},
					})
				},
			},
			{
				// An update (is_read_only flips) must leave the extra project reference alone.
				Config: hclVariableGroupBasicFixture(vgName, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.0.is_read_only", "true"),
					checkSharedWith(true),
				),
			},
		},
	})
}
