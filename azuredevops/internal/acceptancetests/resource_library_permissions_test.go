//go:build (all || resource_library_permissions) && !exclude_resource_library_permissions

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
)

const (
	libraryPermissionsAccNode      = "betterado_library_permissions.permissions"
	libraryPermissionsAccNamespace = "b7e84409-6553-448a-bbb2-af228e07cbeb"
)

// The tests below set permissions for a group they create in the shared fixture
// project, on the library token of that project. The group holds no permission on the
// library before the test, and the resource clears what it set when it is destroyed.

func TestAccLibraryPermissions_SetPermissions(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	// Mixed letter case must not diff once applied (the service reports lower case).
	config := hclLibraryPermissions(groupName, "", `View = "Allow"`, `Administer = "ALLOW"`, `Create = "allow"`, `ViewSecrets = "notset"`, `Use = "allow"`, `Owner = "deny"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkLibraryPermissionsCleared(libraryPermissionsAccNode, "View", "Administer", "Create", "Use", "Owner"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(libraryPermissionsAccNode, "id"),
					resource.TestCheckResourceAttrSet(libraryPermissionsAccNode, "project_id"),
					resource.TestCheckResourceAttrSet(libraryPermissionsAccNode, "principal"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "replace", "true"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.%", "6"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.View", "Allow"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.Administer", "ALLOW"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.ViewSecrets", "notset"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.Owner", "deny"),
					// computed attributes exposed from the ACL
					resource.TestCheckResourceAttrSet(libraryPermissionsAccNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "effective_permissions.View", "allow"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "effective_permissions.Owner", "deny"),
					resource.TestCheckResourceAttrSet(libraryPermissionsAccNode, "inherited_permissions.%"),
					resource.TestCheckResourceAttrSet(libraryPermissionsAccNode, "inherited_permissions.View"),
					checkLibraryPermissionsLive(libraryPermissionsAccNode, map[string]string{
						"View": "allow", "Administer": "allow", "Create": "allow", "ViewSecrets": "notset", "Use": "allow", "Owner": "deny",
					}),
				),
			},
			{
				// Idempotency: the same configuration plans empty.
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccLibraryPermissions_UpdatePermissions(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	config1 := hclLibraryPermissions(groupName, "", `View = "allow"`, `Administer = "allow"`, `Create = "allow"`, `Use = "allow"`, `Owner = "allow"`)
	config2 := hclLibraryPermissions(groupName, "", `View = "allow"`, `Administer = "deny"`, `Use = "notset"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkLibraryPermissionsCleared(libraryPermissionsAccNode, "View", "Administer", "Create", "Use", "Owner"),
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.%", "5"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.Owner", "allow"),
					checkLibraryPermissionsLive(libraryPermissionsAccNode, map[string]string{
						"View": "allow", "Administer": "allow", "Create": "allow", "Use": "allow", "Owner": "allow",
					}),
				),
			},
			{
				// In-place update: Administer flips, Use is switched off, Create and Owner
				// are no longer named and (replace is on) are cleared.
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.%", "3"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.Administer", "deny"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "permissions.Use", "notset"),
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "effective_permissions.Administer", "deny"),
					checkLibraryPermissionsLive(libraryPermissionsAccNode, map[string]string{
						"View": "allow", "Administer": "deny", "Create": "notset", "Use": "notset", "Owner": "notset",
					}),
				),
			},
			{
				Config:             config2,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccLibraryPermissions_import adopts an existing ACE: Read only returns the
// permissions state names, so the import itself names every permission the ACE sets.
// The ID holds the ACL token (which holds a slash) and the principal.
func TestAccLibraryPermissions_import(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	config := hclLibraryPermissions(groupName, "", `View = "allow"`, `Use = "deny"`, `Create = "Allow"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkLibraryPermissionsCleared(libraryPermissionsAccNode, "View", "Use", "Create"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  checkLibraryPermissionsLive(libraryPermissionsAccNode, map[string]string{"View": "allow", "Use": "deny", "Create": "allow"}),
			},
			{
				ResourceName:      libraryPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
				// The configuration spelled Create "Allow"; the import reads the service's lower case.
				ImportStateVerifyIgnore: []string{"permissions.Create"},
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:  libraryPermissionsAccNode,
				ImportState:   true,
				ImportStateId: "Library/not-a-project/vssgp.Uy0xLTktMTIzNDU2",
				ExpectError:   regexp.MustCompile(`not a UUID`),
			},
		},
	})
}

// TestAccLibraryPermissions_replace covers the merge path (replace = false keeps what
// the configuration no longer names) and the switch to replace = true (clears it).
func TestAccLibraryPermissions_replace(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkLibraryPermissionsCleared(libraryPermissionsAccNode, "View", "Use", "Owner"),
		Steps: []resource.TestStep{
			{
				Config: hclLibraryPermissions(groupName, "replace = false", `View = "allow"`, `Use = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "replace", "false"),
					checkLibraryPermissionsLive(libraryPermissionsAccNode, map[string]string{"View": "allow", "Use": "deny"}),
				),
			},
			{
				// Merge: Use is no longer named, so it is left as it is; Owner is added.
				Config: hclLibraryPermissions(groupName, "replace = false", `View = "allow"`, `Owner = "allow"`),
				Check: checkLibraryPermissionsLive(libraryPermissionsAccNode, map[string]string{
					"View": "allow", "Use": "deny", "Owner": "allow",
				}),
			},
			{
				// Replace: whatever the configuration does not name is cleared, the bits
				// the earlier steps wrote and left unmanaged included.
				Config: hclLibraryPermissions(groupName, "replace = true", `View = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(libraryPermissionsAccNode, "replace", "true"),
					checkLibraryPermissionsLive(libraryPermissionsAccNode, map[string]string{
						"View": "allow", "Use": "notset", "Owner": "notset",
					}),
				),
			},
			{
				Config:             hclLibraryPermissions(groupName, "replace = true", `View = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccLibraryPermissions_validation(t *testing.T) {
	const projectID = "11111111-2222-3333-4444-555555555555"
	const principal = "vssgp.Uy0xLTktMTIzNDU2"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_library_permissions" "permissions" {
  project_id  = %q
  principal   = %q
  permissions = { View = "maybe" }
}`, projectID, principal),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)allow.*deny.*notset`),
			},
		},
	})
}

// hclLibraryPermissionsFixture is the shared project and a project group created for
// the test, the principal of the permissions.
func hclLibraryPermissionsFixture(groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_group" "principal" {
  scope        = data.betterado_project.fixture.id
  display_name = %[2]q
}
`, SharedFixtureProjectName, groupName)
}

// hclLibraryPermissions is the library permissions of the test group; extra holds more
// arguments of the resource.
func hclLibraryPermissions(groupName, extra string, permissions ...string) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_library_permissions" "permissions" {
  project_id = data.betterado_project.fixture.id
  principal  = betterado_group.principal.descriptor
  %[2]s
  permissions = {
    %[3]s
  }
}
`, hclLibraryPermissionsFixture(groupName), extra, strings.Join(permissions, "\n    "))
}

// libraryPermissionsLiveACE reads the ACE behind a library_permissions resource
// straight from the API. The resource ID is "<acl token>/<principal>".
func libraryPermissionsLiveACE(s *terraform.State, tfNode string) (*securityhelper.PrincipalACEDetails, string, string, error) {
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
	ns, err := securityhelper.NewSecurityNamespace(context.Background(), clients, securityhelper.SecurityNamespaceIDValues.Library,
		func(_ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, "", "", err
	}
	details, err := ns.GetPrincipalACEDetails(principal)
	return details, token, principal, err
}

// checkLibraryPermissionsLive asserts, against the API and not against state, what the
// principal's ACE holds for each named action (allow, deny or notset).
func checkLibraryPermissionsLive(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// The service can answer a read from before the write for a few seconds, so the
		// assertion is retried for a bounded time (EventuallyGone retries any check that
		// returns an error until it returns nil).
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := libraryPermissionsLiveACE(s, tfNode)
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
			captureLibraryPermissionsEvidence(token, details)
			return nil
		})
	}
}

var libraryPermissionsEvidenceOnce sync.Once

// captureLibraryPermissionsEvidence persists the real ACL GET as live evidence, once.
func captureLibraryPermissionsEvidence(token string, details *securityhelper.PrincipalACEDetails) {
	libraryPermissionsEvidenceOnce.Do(func() {
		url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), libraryPermissionsAccNamespace, token)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-library-permissions", url, details)
	})
}

// checkLibraryPermissionsCleared is the CheckDestroy of the tests above: the resource
// clears what it managed, so the API must show every action it set as not set, or no
// ACL left.
func checkLibraryPermissionsCleared(tfNode string, actions ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := libraryPermissionsLiveACE(s, tfNode)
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
