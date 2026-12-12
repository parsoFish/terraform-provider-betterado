//go:build (all || resource_git_permissions) && !exclude_resource_git_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestAccGitPermissions_projectGroup(t *testing.T) {
	projectName := testutils.GenerateResourceName()

	tfNode := "betterado_git_permissions.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProjectDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitPermissionsProjectGroup(projectName),
				Check: resource.ComposeTestCheckFunc(
					CheckGitPermissionProjectExists(projectName),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "principal"),
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "3"),
				),
			},
		},
	})
}

func TestAccGitPermissions_organizationGroup(t *testing.T) {
	projectName := testutils.GenerateResourceName()

	tfNode := "betterado_git_permissions.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProjectDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitPermissionsOrganizationGroup(projectName),
				Check: resource.ComposeTestCheckFunc(
					CheckGitPermissionProjectExists(projectName),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "principal"),
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "3"),
				),
			},
		},
	})
}

func TestAccGitPermissions_user(t *testing.T) {
	userEmail := os.Getenv("AZDO_TEST_AAD_USER_EMAIL")
	if userEmail == "" {
		t.Skip("Skip test due to AZDO_TEST_AAD_USER_EMAIL not set: it adds a user entitlement to the organisation")
	}
	projectName := testutils.GenerateResourceName()

	tfNode := "betterado_git_permissions.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProjectDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitPermissionsCustomUser(projectName, userEmail),
				Check: resource.ComposeTestCheckFunc(
					CheckGitPermissionProjectExists(projectName),
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttrSet(tfNode, "principal"),
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "3"),
				),
			},
		},
	})
}

func TestAccGitPermissions_builtinUser(t *testing.T) {
	tfNode := "betterado_git_permissions.test"
	var projectID, principal string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		// The test creates an ACE on the shared fixture project, not a project: destroy must clear it.
		CheckDestroy: func(*terraform.State) error {
			return testutils.EventuallyGone(func() error {
				return checkGitPermissionsEntryCleared(projectID, principal, "CreateRepository", "DeleteRepository", "RenameRepository")
			})
		},
		Steps: []resource.TestStep{
			{
				Config: hclGitPermissionsBuiltinUser(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrSet(tfNode, "principal"),
					resource.TestCheckResourceAttr(tfNode, "permissions.%", "3"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources[tfNode]
						if !ok {
							return fmt.Errorf("%s is not in the state", tfNode)
						}
						projectID, principal = rs.Primary.Attributes["project_id"], rs.Primary.Attributes["principal"]
						return nil
					},
				),
			},
		},
	})
}

// checkGitPermissionsEntryCleared reads the principal's entry on the project's Git token and fails while one of the
// actions is still allowed or denied.
func checkGitPermissionsEntryCleared(projectID, principal string, actions ...string) error {
	if projectID == "" || principal == "" {
		return fmt.Errorf("the test did not record the project and the principal it wrote")
	}
	sn, err := securityhelper.NewSecurityNamespace(context.Background(), testutils.GetCheckClient(), securityhelper.SecurityNamespaceIDValues.GitRepositories,
		func(*client.AggregatedClient) (string, error) { return "repoV2/" + projectID, nil })
	if err != nil {
		return err
	}
	details, err := sn.GetPrincipalACEDetails(principal)
	if err != nil {
		return err
	}
	for _, action := range actions {
		if got := details.Explicit[securityhelper.ActionName(action)]; got != "" && got != securityhelper.PermissionTypeValues.NotSet {
			return fmt.Errorf("%s is still %s for %s on project %s after the destroy", action, got, principal, projectID)
		}
	}
	return nil
}

func CheckGitPermissionProjectExists(expectedName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		resource, ok := s.RootModule().Resources["betterado_project.test"]
		if !ok {
			return fmt.Errorf("Did not find a project in the TF state")
		}

		clients := testutils.GetCheckClient()
		id := resource.Primary.ID
		project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{
			ProjectId:           &id,
			IncludeCapabilities: converter.Bool(true),
			IncludeHistory:      converter.Bool(false),
		})
		if err != nil {
			return fmt.Errorf("Project with ID=%s cannot be found!. Error=%v", id, err)
		}

		if *project.Name != expectedName {
			return fmt.Errorf("Project with ID=%s has Name=%s, but expected Name=%s", id, *project.Name, expectedName)
		}

		return nil
	}
}

func hclGitPermissionsProjectGroup(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

data "betterado_group" "test" {
  project_id = betterado_project.test.id
  name       = "Readers"
}

resource "betterado_git_permissions" "test" {
  project_id = betterado_project.test.id
  principal  = data.betterado_group.test.id
  permissions = {
    CreateRepository = "Deny"
    DeleteRepository = "Deny"
    RenameRepository = "NotSet"
  }
}`, projectName)
}

func hclGitPermissionsOrganizationGroup(projectName string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

data "betterado_group" "test" {
  name = "Project Collection Build Service Accounts"
}

resource "betterado_git_permissions" "test" {
  project_id = betterado_project.test.id
  principal  = data.betterado_group.test.id
  permissions = {
    CreateRepository = "Deny"
    DeleteRepository = "Deny"
    RenameRepository = "NotSet"
  }
}`, projectName)
}

func hclGitPermissionsCustomUser(projectName, userEmail string) string {
	return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = "%s"
}

resource "betterado_user_entitlement" "test" {
  principal_name = "%s"
}

resource "betterado_git_permissions" "test" {
  project_id = betterado_project.test.id
  principal  = betterado_user_entitlement.test.descriptor
  permissions = {
    CreateRepository = "Deny"
    DeleteRepository = "Deny"
    RenameRepository = "NotSet"
  }
}`, projectName, userEmail)
}

// hclGitPermissionsBuiltinUser sets Git permissions for the project's own Build Service identity on the shared
// fixture project: the identity of a project leased from the pool keeps the name of the standing project it was
// created under, so the lookup is made on a project whose name never changes.
func hclGitPermissionsBuiltinUser() string {
	return `
data "betterado_project" "project" {
  name = "betterado-standing-demo"
}

data "betterado_client_config" "test" {}

data "betterado_identity_user" "test" {
  name = "${data.betterado_project.project.name} Build Service (${compact(split("/", data.betterado_client_config.test.organization_url))[2]})"
}

resource "betterado_git_permissions" "test" {
  project_id = data.betterado_project.project.id
  principal  = data.betterado_identity_user.test.subject_descriptor
  permissions = {
    CreateRepository = "Deny"
    DeleteRepository = "Allow"
    RenameRepository = "NotSet"
  }
}`
}
