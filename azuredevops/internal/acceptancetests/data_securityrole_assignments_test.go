//go:build (all || data_securityrole_definitions || data_securityrole_assignments) && !(exclude_data_securityrole_definitions && exclude_data_securityrole_assignments)

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
)

// TestAccAzureDevOpsSecurityroles_DataSource_Securityrole_Assignments assigns a
// role on a throwaway pipeline environment in the shared fixture project and
// reads it back through betterado_securityrole_assignments, asserting every
// field of the assignment, then re-plans for idempotency. The environment (and
// with it the assignment) is destroyed by the test.
func TestAccAzureDevOpsSecurityroles_DataSource_Securityrole_Assignments(t *testing.T) {
	envName := testutils.GenerateResourceName()
	config := hclSecurityRoleAssignmentsDataSource(envName)
	tfNode := "data.betterado_securityrole_assignments.env"
	groupNode := "data.betterado_group.contributors"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecRoleEnvironmentDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "scope", secRoleEnvironmentScope),
					resource.TestCheckResourceAttrPair(tfNode, "resource_id", "betterado_securityrole_assignment.contributors", "resource_id"),
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttrSet(tfNode, "assignments.#"),
					// A non-default role (User) explicitly assigned to the group.
					resource.TestCheckTypeSetElemNestedAttrs(tfNode, "assignments.*", map[string]string{
						"role_name":              "User",
						"role_display_name":      "User",
						"role_identifier":        secRoleEnvironmentScope + ".User",
						"role_description":       "User can view the environment and use it in a pipeline.",
						"role_allow_permissions": "17",
						"role_deny_permissions":  "0",
						"access":                 "assigned",
						"access_display_name":    "Assigned",
					}),
					checkSecRoleAssignmentIdentity(tfNode, groupNode),
					captureSecurityRoleAssignmentsEvidence(tfNode),
				),
			},
			{
				// Idempotency: re-plan produces no diff.
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclSecurityRoleAssignmentsDataSource builds an environment in the shared
// fixture project, assigns the project's Contributors group the User role on it
// and lists the environment's assignments.
func hclSecurityRoleAssignmentsDataSource(envName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

data "betterado_group" "contributors" {
  project_id = data.betterado_project.fixture.id
  name       = "Contributors"
}

resource "betterado_environment" "env" {
  project_id = data.betterado_project.fixture.id
  name       = %[1]q
}

resource "betterado_securityrole_assignment" "contributors" {
  scope       = %[3]q
  resource_id = "${data.betterado_project.fixture.id}_${betterado_environment.env.id}"
  identity_id = data.betterado_group.contributors.origin_id
  role_name   = "User"
}

data "betterado_securityrole_assignments" "env" {
  scope       = betterado_securityrole_assignment.contributors.scope
  resource_id = betterado_securityrole_assignment.contributors.resource_id
}
`, envName, SharedFixtureProjectName, secRoleEnvironmentScope)
}

// checkSecRoleAssignmentIdentity asserts the listed assignment carries the
// group's identity id, display name and unique name as the live API reports
// them (read back through the SDK, not copied from Terraform state).
func checkSecRoleAssignmentIdentity(tfNode, groupNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not in state", tfNode)
		}
		group, ok := s.RootModule().Resources[groupNode]
		if !ok {
			return fmt.Errorf("data source %s not in state", groupNode)
		}
		wantID := group.Primary.Attributes["origin_id"]

		clients, err := secRoleDirectClient()
		if err != nil {
			return fmt.Errorf("building direct client: %w", err)
		}
		scope, resourceID := ds.Primary.Attributes["scope"], ds.Primary.Attributes["resource_id"]
		live, err := clients.SecurityRolesClient.ListSecurityRoleAssignments(context.Background(), &sdkroles.ListSecurityRoleAssignmentsArgs{
			Scope: &scope, ResourceId: &resourceID,
		})
		if err != nil {
			return fmt.Errorf("listing live assignments: %w", err)
		}
		var displayName, uniqueName string
		for _, a := range *live {
			if a.Identity != nil && a.Identity.ID != nil && strings.EqualFold(*a.Identity.ID, wantID) {
				displayName, uniqueName = secRoleDeref(a.Identity.DisplayName), secRoleDeref(a.Identity.UniqueName)
			}
		}
		if displayName == "" {
			return fmt.Errorf("live API lists no assignment for identity %s on %s/%s", wantID, scope, resourceID)
		}

		return resource.TestCheckTypeSetElemNestedAttrs(tfNode, "assignments.*", map[string]string{
			"identity_id":           wantID,
			"identity_display_name": displayName,
			"identity_unique_name":  uniqueName,
			"role_name":             "User",
		})(s)
	}
}

func secRoleDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// checkSecRoleEnvironmentDestroyed verifies via the API that the environment
// created by the test is gone.
func checkSecRoleEnvironmentDestroyed(s *terraform.State) error {
	clients, err := secRoleDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_environment" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("environment ID %q cannot be parsed: %w", res.Primary.ID, err)
		}
		project := res.Primary.Attributes["project_id"]
		// The service can keep serving a deleted environment for a few seconds.
		if err := testutils.EventuallyGone(func() error {
			if _, err := clients.TaskAgentClient.GetEnvironmentById(context.Background(), taskagent.GetEnvironmentByIdArgs{
				Project:       converter.String(project),
				EnvironmentId: &id,
			}); err == nil {
				return fmt.Errorf("environment %d still exists after destroy", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// captureSecurityRoleAssignmentsEvidence records the live assignments list as
// demo evidence. Best-effort: a failure never fails the test.
func captureSecurityRoleAssignmentsEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		clients, err := secRoleDirectClient()
		if err != nil {
			return nil //nolint:nilerr
		}
		scope, resourceID := ds.Primary.Attributes["scope"], ds.Primary.Attributes["resource_id"]
		live, err := clients.SecurityRolesClient.ListSecurityRoleAssignments(context.Background(), &sdkroles.ListSecurityRoleAssignmentsArgs{
			Scope: &scope, ResourceId: &resourceID,
		})
		if err != nil || live == nil {
			return nil //nolint:nilerr
		}
		url := fmt.Sprintf("%s/_apis/securityroles/scopes/%s/roleassignments/resources/%s?api-version=7.1-preview.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), scope, resourceID)
		_ = testutils.CaptureLiveEvidence("acceptance-data-securityrole-assignments", url, *live)
		return nil
	}
}
