//go:build (all || resource_variable_group_permissions) && !exclude_resource_variable_group_permissions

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
	variableGroupPermissionsAccNode      = "betterado_variable_group_permissions.permissions"
	variableGroupPermissionsAccNamespace = "b7e84409-6553-448a-bbb2-af228e07cbeb"
)

// The tests below set permissions for a group they create in the shared fixture
// project, on the token of a variable group they create there too. The group holds no
// permission on the variable group before the test, and the resource clears what it
// set when it is destroyed.

func TestAccVariableGroupPermissions_SetPermissions(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	// Mixed letter case must not diff once applied (the service reports lower case).
	config := hclVariableGroupPermissions(groupName, "", `View = "Allow"`, `Administer = "ALLOW"`, `Create = "allow"`, `ViewSecrets = "notset"`, `Use = "allow"`, `Owner = "deny"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupPermissionsCleared(variableGroupPermissionsAccNode, "View", "Administer", "Create", "Use", "Owner"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(variableGroupPermissionsAccNode, "id"),
					resource.TestCheckResourceAttrSet(variableGroupPermissionsAccNode, "project_id"),
					resource.TestCheckResourceAttrSet(variableGroupPermissionsAccNode, "variable_group_id"),
					resource.TestCheckResourceAttrSet(variableGroupPermissionsAccNode, "principal"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "replace", "true"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.%", "6"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.View", "Allow"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.Administer", "ALLOW"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.ViewSecrets", "notset"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.Owner", "deny"),
					// computed attributes exposed from the ACL
					resource.TestCheckResourceAttrSet(variableGroupPermissionsAccNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "effective_permissions.View", "allow"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "effective_permissions.Owner", "deny"),
					resource.TestCheckResourceAttrSet(variableGroupPermissionsAccNode, "inherited_permissions.%"),
					resource.TestCheckResourceAttrSet(variableGroupPermissionsAccNode, "inherited_permissions.View"),
					checkVariableGroupPermissionsLive(variableGroupPermissionsAccNode, map[string]string{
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

func TestAccVariableGroupPermissions_UpdatePermissions(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	config1 := hclVariableGroupPermissions(groupName, "", `View = "allow"`, `Administer = "allow"`, `Create = "allow"`, `Use = "allow"`, `Owner = "allow"`)
	config2 := hclVariableGroupPermissions(groupName, "", `View = "allow"`, `Administer = "deny"`, `Use = "notset"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupPermissionsCleared(variableGroupPermissionsAccNode, "View", "Administer", "Create", "Use", "Owner"),
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.%", "5"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.Owner", "allow"),
					checkVariableGroupPermissionsLive(variableGroupPermissionsAccNode, map[string]string{
						"View": "allow", "Administer": "allow", "Create": "allow", "Use": "allow", "Owner": "allow",
					}),
				),
			},
			{
				// In-place update: Administer flips, Use is switched off, Create and Owner
				// are no longer named and (replace is on) are cleared.
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.%", "3"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.Administer", "deny"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "permissions.Use", "notset"),
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "effective_permissions.Administer", "deny"),
					checkVariableGroupPermissionsLive(variableGroupPermissionsAccNode, map[string]string{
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

// TestAccVariableGroupPermissions_import adopts an existing ACE: Read only returns the
// permissions state names, so the import itself names every permission the ACE sets.
// The ID holds the ACL token (which holds a slash) and the principal.
func TestAccVariableGroupPermissions_import(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	config := hclVariableGroupPermissions(groupName, "", `View = "allow"`, `Use = "deny"`, `Create = "Allow"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupPermissionsCleared(variableGroupPermissionsAccNode, "View", "Use", "Create"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  checkVariableGroupPermissionsLive(variableGroupPermissionsAccNode, map[string]string{"View": "allow", "Use": "deny", "Create": "allow"}),
			},
			{
				ResourceName:      variableGroupPermissionsAccNode,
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
				ResourceName:  variableGroupPermissionsAccNode,
				ImportState:   true,
				ImportStateId: "Library/not-a-project/VariableGroup/1/vssgp.Uy0xLTktMTIzNDU2",
				ExpectError:   regexp.MustCompile(`not\s+a\s+UUID`),
			},
		},
	})
}

// TestAccVariableGroupPermissions_replace covers the merge path (replace = false keeps what
// the configuration no longer names) and the switch to replace = true (clears it).
func TestAccVariableGroupPermissions_replace(t *testing.T) {
	groupName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkVariableGroupPermissionsCleared(variableGroupPermissionsAccNode, "View", "Use", "Owner"),
		Steps: []resource.TestStep{
			{
				Config: hclVariableGroupPermissions(groupName, "replace = false", `View = "allow"`, `Use = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "replace", "false"),
					checkVariableGroupPermissionsLive(variableGroupPermissionsAccNode, map[string]string{"View": "allow", "Use": "deny"}),
				),
			},
			{
				// Merge: Use is no longer named, so it is left as it is; Owner is added.
				Config: hclVariableGroupPermissions(groupName, "replace = false", `View = "allow"`, `Owner = "allow"`),
				Check: checkVariableGroupPermissionsLive(variableGroupPermissionsAccNode, map[string]string{
					"View": "allow", "Use": "deny", "Owner": "allow",
				}),
			},
			{
				// Replace: whatever the configuration does not name is cleared, the bits
				// the earlier steps wrote and left unmanaged included.
				Config: hclVariableGroupPermissions(groupName, "replace = true", `View = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(variableGroupPermissionsAccNode, "replace", "true"),
					checkVariableGroupPermissionsLive(variableGroupPermissionsAccNode, map[string]string{
						"View": "allow", "Use": "notset", "Owner": "notset",
					}),
				),
			},
			{
				Config:             hclVariableGroupPermissions(groupName, "replace = true", `View = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccVariableGroupPermissions_validation(t *testing.T) {
	const projectID = "11111111-2222-3333-4444-555555555555"
	const principal = "vssgp.Uy0xLTktMTIzNDU2"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_variable_group_permissions" "permissions" {
  project_id        = %q
  variable_group_id = "1"
  principal         = %q
  permissions       = { View = "maybe" }
}`, projectID, principal),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)allow.*deny.*notset`),
			},
		},
	})
}

// hclVariableGroupPermissionsFixture is the shared project, a variable group and a
// project group created for the test, the principal of the permissions.
func hclVariableGroupPermissionsFixture(groupName string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_group" "principal" {
  scope        = data.betterado_project.fixture.id
  display_name = %[2]q
}

resource "betterado_variable_group" "example" {
  project_id   = data.betterado_project.fixture.id
  name         = %[2]q
  description  = "Test Description"
  allow_access = true

  variable {
    name  = "key1"
    value = "val1"
  }
}
`, SharedFixtureProjectName, groupName)
}

// hclVariableGroupPermissions is the variable group permissions of the test group; extra holds more
// arguments of the resource.
func hclVariableGroupPermissions(groupName, extra string, permissions ...string) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_variable_group_permissions" "permissions" {
  project_id        = data.betterado_project.fixture.id
  variable_group_id = betterado_variable_group.example.id
  principal         = betterado_group.principal.descriptor
  %[2]s
  permissions = {
    %[3]s
  }
}
`, hclVariableGroupPermissionsFixture(groupName), extra, strings.Join(permissions, "\n    "))
}

// variableGroupPermissionsLiveACE reads the ACE behind a variable_group_permissions resource
// straight from the API. The resource ID is "<acl token>/<principal>".
func variableGroupPermissionsLiveACE(s *terraform.State, tfNode string) (*securityhelper.PrincipalACEDetails, string, string, error) {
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

// checkVariableGroupPermissionsLive asserts, against the API and not against state, what the
// principal's ACE holds for each named action (allow, deny or notset).
func checkVariableGroupPermissionsLive(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// The service can answer a read from before the write for a few seconds, so the
		// assertion is retried for a bounded time (EventuallyGone retries any check that
		// returns an error until it returns nil).
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := variableGroupPermissionsLiveACE(s, tfNode)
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
			captureVariableGroupPermissionsEvidence(token, details)
			return nil
		})
	}
}

var variableGroupPermissionsEvidenceOnce sync.Once

// captureVariableGroupPermissionsEvidence persists the real ACL GET as live evidence, once.
func captureVariableGroupPermissionsEvidence(token string, details *securityhelper.PrincipalACEDetails) {
	variableGroupPermissionsEvidenceOnce.Do(func() {
		url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), variableGroupPermissionsAccNamespace, token)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-variable-group-permissions", url, details)
	})
}

// checkVariableGroupPermissionsCleared is the CheckDestroy of the tests above: the resource
// clears what it managed, so the API must show every action it set as not set, or no
// ACL left.
func checkVariableGroupPermissionsCleared(tfNode string, actions ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := variableGroupPermissionsLiveACE(s, tfNode)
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
