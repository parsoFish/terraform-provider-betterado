//go:build (all || resource_variable_group) && !exclude_resource_variable_group

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// sharingOptInEnv names the opt-in for the sharing test: the live organisation used for
// live tests answers "Sharing of variable group is not allowed" to a share request, so the
// scenario can only run against an organisation where variable group sharing is permitted.
const sharingOptInEnv = "AZDO_TEST_VARIABLE_GROUP_SHARING"

// TestAccVariableGroup_updateKeepsSharedProjects verifies that updating a variable group that
// was shared to another project (outside Terraform) does not unshare it.
func TestAccVariableGroup_updateKeepsSharedProjects(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv(sharingOptInEnv) == "" {
		t.Skipf("variable group sharing is not allowed in every organisation: %s not set", sharingOptInEnv)
	}
	if os.Getenv("AZDO_TEST_OWN_PROJECT") == "" {
		t.Skip("org project cap: this test needs a project of its own; AZDO_TEST_OWN_PROJECT not set")
	}

	vgName := testutils.GenerateResourceName()
	// The second project is declared in the configuration, so the project pool leases it.
	otherProjectName := testutils.GenerateResourceName()
	const otherProjectNode = "betterado_project.project"
	config := func(readOnly bool) string {
		return hclVariableGroupBasicFixture(vgName, readOnly) + "\n" + testutils.HclProjectResource(otherProjectName)
	}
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
				Config: config(false),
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
					other, ok := s.RootModule().Resources[otherProjectNode]
					if !ok {
						return fmt.Errorf("%s not found in the state", otherProjectNode)
					}
					sharedWith, err = uuid.Parse(other.Primary.ID)
					if err != nil {
						return fmt.Errorf("project id %q: %w", other.Primary.ID, err)
					}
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
				Config: config(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfVarGroupNode, "variable.0.is_read_only", "true"),
					checkSharedWith(true),
				),
			},
		},
	})
}
