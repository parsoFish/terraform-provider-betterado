//go:build (all || resource_build_folder_permissions) && !exclude_resource_build_folder_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	buildFolderPermissionsAccNode      = "betterado_build_folder_permissions.test"
	buildFolderPermissionsAccNamespace = "33344d9c-fc72-4d6f-aba5-fa317101a7e9"
)

// The tests below set permissions for the Readers group of the shared fixture project
// on the token of a build folder they create, so destroying the folder removes
// everything they wrote. None of them touches the project's root folder.

func TestAccBuildFolderPermissions_lifecycle(t *testing.T) {
	folder := `\` + testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildFolderPermissionsCleared(buildFolderPermissionsAccNode, "ViewBuilds", "QueueBuilds", "DeleteBuilds"),
		Steps: []resource.TestStep{
			{
				// Mixed letter case must not diff once applied (the service reports lower case).
				Config: hclBuildFolderPermissionsFolder(folder, "", `ViewBuilds   = "Allow"`, `QueueBuilds  = "DENY"`, `DeleteBuilds = "Allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(buildFolderPermissionsAccNode, "id"),
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "replace", "true"),
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "permissions.%", "3"),
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "permissions.ViewBuilds", "Allow"),
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "inherit_permissions", "true"),
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "effective_permissions.ViewBuilds", "allow"),
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "effective_permissions.QueueBuilds", "deny"),
					resource.TestCheckResourceAttrSet(buildFolderPermissionsAccNode, "inherited_permissions.%"),
					checkBuildFolderPermissionsLive(buildFolderPermissionsAccNode, map[string]string{
						"ViewBuilds": "allow", "QueueBuilds": "deny", "DeleteBuilds": "allow",
					}),
				),
			},
			{
				// Idempotency: the same configuration plans empty.
				Config:             hclBuildFolderPermissionsFolder(folder, "", `ViewBuilds   = "Allow"`, `QueueBuilds  = "DENY"`, `DeleteBuilds = "Allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// In-place update: two values flip and DeleteBuilds is removed from the map.
				Config: hclBuildFolderPermissionsFolder(folder, "", `ViewBuilds  = "deny"`, `QueueBuilds = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "permissions.%", "2"),
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "permissions.ViewBuilds", "deny"),
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "permissions.QueueBuilds", "allow"),
					resource.TestCheckNoResourceAttr(buildFolderPermissionsAccNode, "permissions.DeleteBuilds"),
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "effective_permissions.ViewBuilds", "deny"),
					checkBuildFolderPermissionsLive(buildFolderPermissionsAccNode, map[string]string{
						"ViewBuilds": "deny", "QueueBuilds": "allow", "DeleteBuilds": "notset",
					}),
				),
			},
			{
				ResourceName:      buildFolderPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             hclBuildFolderPermissionsFolder(folder, "", `ViewBuilds  = "deny"`, `QueueBuilds = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccBuildFolderPermissions_importNestedFolder imports the ACE of a folder below
// another one: the folder's slashes are part of the ACL token and of the import ID.
func TestAccBuildFolderPermissions_importNestedFolder(t *testing.T) {
	parent := `\` + testutils.GenerateResourceName()
	folder := parent + `\child`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildFolderPermissionsCleared(buildFolderPermissionsAccNode, "ViewBuilds"),
		Steps: []resource.TestStep{
			{
				Config: hclBuildFolderPermissionsFolder(folder, "", `ViewBuilds = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "path", folder),
					checkBuildFolderPermissionsLive(buildFolderPermissionsAccNode, map[string]string{"ViewBuilds": "deny"}),
				),
			},
			{
				ResourceName:      buildFolderPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             hclBuildFolderPermissionsFolder(folder, "", `ViewBuilds = "deny"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccBuildFolderPermissions_replace(t *testing.T) {
	folder := `\` + testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildFolderPermissionsCleared(buildFolderPermissionsAccNode, "ViewBuilds", "QueueBuilds"),
		Steps: []resource.TestStep{
			{
				Config: hclBuildFolderPermissionsFolder(folder, "replace = false", `ViewBuilds  = "allow"`, `QueueBuilds = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "replace", "false"),
					checkBuildFolderPermissionsLive(buildFolderPermissionsAccNode, map[string]string{"ViewBuilds": "allow", "QueueBuilds": "deny"}),
				),
			},
			{
				// Merge: QueueBuilds is no longer named, so it is left as it is.
				Config: hclBuildFolderPermissionsFolder(folder, "replace = false", `ViewBuilds = "allow"`),
				Check:  checkBuildFolderPermissionsLive(buildFolderPermissionsAccNode, map[string]string{"ViewBuilds": "allow", "QueueBuilds": "deny"}),
			},
			{
				// Replace: whatever the configuration does not name is cleared.
				Config: hclBuildFolderPermissionsFolder(folder, "replace = true", `ViewBuilds = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(buildFolderPermissionsAccNode, "replace", "true"),
					checkBuildFolderPermissionsLive(buildFolderPermissionsAccNode, map[string]string{"ViewBuilds": "allow", "QueueBuilds": "notset"}),
				),
			},
			{
				Config:             hclBuildFolderPermissionsFolder(folder, "replace = true", `ViewBuilds = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccBuildFolderPermissions_folderDeletedOutsideTerraform removes the folder in a
// step that leaves the permissions resource in the configuration (its path a literal,
// so nothing orders the two). Afterwards a refresh finds no folder: the resource drops
// out of state (the plan wants to create it again) instead of failing with an error.
func TestAccBuildFolderPermissions_folderDeletedOutsideTerraform(t *testing.T) {
	folder := `\` + testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildFolderPermissionsFolder(folder, "", `ViewBuilds = "deny"`),
				Check:  checkBuildFolderPermissionsLive(buildFolderPermissionsAccNode, map[string]string{"ViewBuilds": "deny"}),
			},
			{
				// The folder goes; the apply plans and applies no change to the permissions.
				Config:             hclBuildFolderPermissionsOrphan(folder, `ViewBuilds = "deny"`),
				ExpectNonEmptyPlan: true,
			},
			{
				// Refresh: the permissions are gone with the folder, not an error.
				Config:             hclBuildFolderPermissionsOrphan(folder, `ViewBuilds = "deny"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccBuildFolderPermissions_validation(t *testing.T) {
	const projectID = "11111111-2222-3333-4444-555555555555"
	const principal = "vssgp.Uy0xLTktMTIzNDU2"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_build_folder_permissions" "test" {
  project_id  = %q
  principal   = %q
  path        = "\\"
  permissions = { ViewBuilds = "maybe" }
}`, projectID, principal),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)allow.*deny.*notset`),
			},
		},
	})
}

// hclBuildFolderPermissionsFolder is a build folder in the shared fixture project plus
// the permissions of its Readers group; extra holds more arguments of the resource.
func hclBuildFolderPermissionsFolder(folder, extra string, permissions ...string) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_build_folder_permissions" "test" {
  project_id = data.betterado_project.fixture.id
  path       = betterado_build_folder.test.path
  principal  = data.betterado_group.readers.id
  %[2]s
  permissions = {
    %[3]s
  }
}
`, hclBuildFolderPermissionsFixture(folder), extra, strings.Join(permissions, "\n    "))
}

// hclBuildFolderPermissionsOrphan is hclBuildFolderPermissionsFolder without the
// folder: the permissions name its path as a literal.
func hclBuildFolderPermissionsOrphan(folder string, permissions ...string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.fixture.id
  name       = "Readers"
}

resource "betterado_build_folder_permissions" "test" {
  project_id = data.betterado_project.fixture.id
  path       = %[2]q
  principal  = data.betterado_group.readers.id
  permissions = {
    %[3]s
  }
}
`, SharedFixtureProjectName, folder, strings.Join(permissions, "\n    "))
}

// hclBuildFolderPermissionsFixture is the shared project, its Readers group and a
// build folder (nested folders get their parents too).
func hclBuildFolderPermissionsFixture(folder string) string {
	var parents strings.Builder
	dependsOn := ""
	if i := strings.LastIndex(folder, `\`); i > 0 {
		fmt.Fprintf(&parents, `
resource "betterado_build_folder" "parent" {
  project_id = data.betterado_project.fixture.id
  path       = %q
}
`, folder[:i])
		dependsOn = "depends_on = [betterado_build_folder.parent]"
	}
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.fixture.id
  name       = "Readers"
}
%[3]s
resource "betterado_build_folder" "test" {
  project_id = data.betterado_project.fixture.id
  path       = %[2]q
  %[4]s
}
`, SharedFixtureProjectName, folder, parents.String(), dependsOn)
}

// buildFolderPermissionsLiveACE reads the ACE behind a build_folder_permissions
// resource straight from the API. The resource ID is "<acl token>/<principal>".
func buildFolderPermissionsLiveACE(s *terraform.State, tfNode string) (*securityhelper.PrincipalACEDetails, string, string, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, "", "", fmt.Errorf("resource %s not found in state", tfNode)
	}
	id := res.Primary.ID
	i := strings.LastIndex(id, "/")
	if i <= 0 {
		return nil, "", "", fmt.Errorf("unexpected resource ID %q", id)
	}
	token, principal := id[:i], id[i+1:]
	clients, err := getDirectClient()
	if err != nil {
		return nil, "", "", err
	}
	ns, err := securityhelper.NewSecurityNamespace(context.Background(), clients, securityhelper.SecurityNamespaceIDValues.Build,
		func(_ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, "", "", err
	}
	details, err := ns.GetPrincipalACEDetails(principal)
	return details, token, principal, err
}

// checkBuildFolderPermissionsLive asserts, against the API and not against state, what
// the principal's ACE holds for each named action (allow, deny or notset).
func checkBuildFolderPermissionsLive(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// The service can answer a read from before the write for a few seconds, so the
		// assertion is retried for a bounded time (EventuallyGone retries any check that
		// returns an error until it returns nil).
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := buildFolderPermissionsLiveACE(s, tfNode)
			if err != nil {
				return err
			}
			if !details.ACLExists {
				return fmt.Errorf("the API has no ACL for token %s", token)
			}
			for action, perm := range want {
				if got := string(details.Explicit[securityhelper.ActionName(action)]); got != perm {
					return fmt.Errorf("%s for %s on %s: the API says %q, want %q", action, principal, token, got, perm)
				}
			}
			captureBuildFolderPermissionsEvidence(token, details)
			return nil
		})
	}
}

var buildFolderPermissionsEvidenceOnce sync.Once

// captureBuildFolderPermissionsEvidence persists the real ACL GET as live evidence, once.
func captureBuildFolderPermissionsEvidence(token string, details *securityhelper.PrincipalACEDetails) {
	buildFolderPermissionsEvidenceOnce.Do(func() {
		url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), buildFolderPermissionsAccNamespace, token)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-build-folder-permissions", url, details)
	})
}

// checkBuildFolderPermissionsCleared is the CheckDestroy of the tests above: the resource
// clears what it managed (and the folder goes with its ACL), so the API must show every
// action it set as not set, or no ACL left.
func checkBuildFolderPermissionsCleared(tfNode string, actions ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := buildFolderPermissionsLiveACE(s, tfNode)
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if !details.ACLExists {
				return nil
			}
			for _, action := range actions {
				if got := details.Explicit[securityhelper.ActionName(action)]; got != securityhelper.PermissionTypeValues.NotSet {
					return fmt.Errorf("%s for %s on %s is still %q after destroy", action, principal, token, got)
				}
			}
			return nil
		})
	}
}
