//go:build (all || resource_release_definition_permissions) && !exclude_resource_release_definition_permissions

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/datahelper"
)

func TestAccReleaseDefinitionPermissions_SetPermissions(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	config := hclReleaseDefinitionPermissions(fixture, map[string]string{
		"ViewReleases":           "Allow",
		"EditReleaseEnvironment": "NotSet",
		"DeleteReleases":         "Deny",
		"CreateReleases":         "Deny",
	})
	tfNodeRoot := "betterado_release_definition_permissions.permissions"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "release_definition_id"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "4"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.ViewReleases", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.EditReleaseEnvironment", "NotSet"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.DeleteReleases", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.CreateReleases", "Deny"),
				),
			},
			{
				// idempotency check: plan after apply must be empty
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccReleaseDefinitionPermissions_UpdatePermissions(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	config1 := hclReleaseDefinitionPermissions(fixture, map[string]string{
		"ViewReleases":           "Deny",
		"EditReleaseEnvironment": "NotSet",
		"DeleteReleases":         "Deny",
		"CreateReleases":         "Deny",
	})
	config2 := hclReleaseDefinitionPermissions(fixture, map[string]string{
		"ViewReleases":           "Allow",
		"EditReleaseEnvironment": "Allow",
		"DeleteReleases":         "Deny",
		"CreateReleases":         "NotSet",
	})
	tfNodeRoot := "betterado_release_definition_permissions.permissions"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "release_definition_id"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "4"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.ViewReleases", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.EditReleaseEnvironment", "NotSet"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.DeleteReleases", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.CreateReleases", "Deny"),
				),
			},
			{
				// idempotency check after first apply
				Config:             config1,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "release_definition_id"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "4"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.ViewReleases", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.EditReleaseEnvironment", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.DeleteReleases", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.CreateReleases", "NotSet"),
				),
			},
			{
				// idempotency check after update apply
				Config:             config2,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccReleaseDefinitionPermissions_AllWritablePermissions(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	tfNodeRoot := "betterado_release_definition_permissions.permissions"

	allPerms := map[string]string{
		"ViewReleases":                 "Allow",
		"EditReleaseEnvironment":       "Deny",
		"DeleteReleases":               "Deny",
		"ManageReleaseSettings":        "Allow",
		"ViewReleaseDefinition":        "Allow",
		"EditReleaseDefinition":        "Allow",
		"DeleteReleaseDefinition":      "Deny",
		"ManageReleaseApprovers":       "NotSet",
		"CreateReleases":               "Allow",
		"ManageReleases":               "Allow",
		"AdministerReleasePermissions": "Deny",
		"ManageDeployments":            "Allow",
	}
	config := hclReleaseDefinitionPermissions(fixture, allPerms)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "release_definition_id"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "12"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.ViewReleases", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.EditReleaseEnvironment", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.DeleteReleases", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.ManageReleaseSettings", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.ViewReleaseDefinition", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.EditReleaseDefinition", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.DeleteReleaseDefinition", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.ManageReleaseApprovers", "NotSet"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.CreateReleases", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.ManageReleases", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.AdministerReleasePermissions", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.ManageDeployments", "Allow"),
				),
			},
			{
				// idempotency check: plan after apply must be empty
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// hclReleaseDefinitionPermissions builds HCL for testing betterado_release_definition_permissions.
// It uses the shared fixture project (no inline betterado_project block), creates a minimal
// release definition with attribute syntax, looks up the Readers group, and applies the given
// permissions map to that group on the release definition.
func hclReleaseDefinitionPermissions(fixture SharedFixtureResult, permissions map[string]string) string {
	rootPermissions := datahelper.JoinMap(permissions, "=", "\n")
	releaseName := testutils.GenerateResourceName()

	return fmt.Sprintf(`
resource "betterado_release_definition" "release" {
  project_id = %[1]q
  name       = %[2]q

  stages = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    # ADO requires BOTH pre- and post-deploy approvals to be non-empty on a
    # stage (VS402877) — see resource_release_definition_test.go.
    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}

data "betterado_group" "tf-project-readers" {
  project_id = %[1]q
  name       = "Readers"
}

resource "betterado_release_definition_permissions" "permissions" {
  project_id            = %[1]q
  principal             = data.betterado_group.tf-project-readers.id
  release_definition_id = betterado_release_definition.release.id

  permissions = {
    %[3]s
  }
}
`, fixture.ProjectID, releaseName, rootPermissions)
}
