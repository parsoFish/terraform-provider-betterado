//go:build (all || resource_servicehook_permissions) && !exclude_resource_servicehook_permissions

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
	servicehookPermissionsAccNode      = "betterado_servicehook_permissions.acctest"
	servicehookPermissionsAccNamespace = "cb594ebe-87dd-4fc9-ac2c-6a10a4c92046"
)

// The tests below set the service hook permissions of the Readers group of the shared
// fixture project on the project's token. Every test uses the same token and principal,
// so they run one after the other (resource.Test, not ParallelTest) and each one clears
// what it set when it is destroyed.

func TestAccServiceHookPermissions_SetPermissions(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookPermissionsCleared(servicehookPermissionsAccNode, "ViewSubscriptions", "EditSubscriptions", "DeleteSubscriptions", "PublishEvents"),
		Steps: []resource.TestStep{
			{
				// Mixed letter case must not diff once applied (the service reports lower case).
				Config: hclServiceHookPermissions("", `ViewSubscriptions   = "Deny"`, `EditSubscriptions   = "NotSet"`, `DeleteSubscriptions = "DENY"`, `PublishEvents       = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(servicehookPermissionsAccNode, "id"),
					resource.TestCheckResourceAttrSet(servicehookPermissionsAccNode, "project_id"),
					resource.TestCheckResourceAttrSet(servicehookPermissionsAccNode, "principal"),
					resource.TestCheckNoResourceAttr(servicehookPermissionsAccNode, "path"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "replace", "true"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.ViewSubscriptions", "Deny"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.EditSubscriptions", "NotSet"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.DeleteSubscriptions", "DENY"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.PublishEvents", "deny"),
					// computed attributes
					resource.TestCheckResourceAttrSet(servicehookPermissionsAccNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "effective_permissions.ViewSubscriptions", "deny"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "effective_permissions.PublishEvents", "deny"),
					resource.TestCheckResourceAttrSet(servicehookPermissionsAccNode, "inherited_permissions.%"),
					checkServicehookPermissionsLive(servicehookPermissionsAccNode, map[string]string{
						"ViewSubscriptions": "deny", "EditSubscriptions": "notset", "DeleteSubscriptions": "deny", "PublishEvents": "deny",
					}),
				),
			},
			{
				// Idempotency: the same configuration plans empty.
				Config:             hclServiceHookPermissions("", `ViewSubscriptions   = "Deny"`, `EditSubscriptions   = "NotSet"`, `DeleteSubscriptions = "DENY"`, `PublishEvents       = "deny"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccServiceHookPermissions_UpdatePermissions(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookPermissionsCleared(servicehookPermissionsAccNode, "ViewSubscriptions", "EditSubscriptions", "DeleteSubscriptions", "PublishEvents"),
		Steps: []resource.TestStep{
			{
				Config: hclServiceHookPermissions("", `ViewSubscriptions   = "allow"`, `EditSubscriptions   = "notset"`, `DeleteSubscriptions = "deny"`, `PublishEvents       = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.ViewSubscriptions", "allow"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.EditSubscriptions", "notset"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.DeleteSubscriptions", "deny"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.PublishEvents", "deny"),
					checkServicehookPermissionsLive(servicehookPermissionsAccNode, map[string]string{
						"ViewSubscriptions": "allow", "EditSubscriptions": "notset", "DeleteSubscriptions": "deny", "PublishEvents": "deny",
					}),
				),
			},
			{
				Config: hclServiceHookPermissions("", `ViewSubscriptions   = "deny"`, `EditSubscriptions   = "deny"`, `DeleteSubscriptions = "allow"`, `PublishEvents       = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.ViewSubscriptions", "deny"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.EditSubscriptions", "deny"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.DeleteSubscriptions", "allow"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "permissions.PublishEvents", "allow"),
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "effective_permissions.PublishEvents", "allow"),
					checkServicehookPermissionsLive(servicehookPermissionsAccNode, map[string]string{
						"ViewSubscriptions": "deny", "EditSubscriptions": "deny", "DeleteSubscriptions": "allow", "PublishEvents": "allow",
					}),
				),
			},
			{
				Config:             hclServiceHookPermissions("", `ViewSubscriptions   = "deny"`, `EditSubscriptions   = "deny"`, `DeleteSubscriptions = "allow"`, `PublishEvents       = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Everything the ACE sets is named, so the import reads back exactly this state.
				ResourceName:      servicehookPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             hclServiceHookPermissions("", `ViewSubscriptions   = "deny"`, `EditSubscriptions   = "deny"`, `DeleteSubscriptions = "allow"`, `PublishEvents       = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccServiceHookPermissions_replace(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookPermissionsCleared(servicehookPermissionsAccNode, "ViewSubscriptions", "EditSubscriptions"),
		Steps: []resource.TestStep{
			{
				Config: hclServiceHookPermissions("replace = false", `ViewSubscriptions = "allow"`, `EditSubscriptions = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "replace", "false"),
					checkServicehookPermissionsLive(servicehookPermissionsAccNode, map[string]string{"ViewSubscriptions": "allow", "EditSubscriptions": "deny"}),
				),
			},
			{
				// Merge: EditSubscriptions is no longer named, so it is left as it is.
				Config: hclServiceHookPermissions("replace = false", `ViewSubscriptions = "allow"`),
				Check:  checkServicehookPermissionsLive(servicehookPermissionsAccNode, map[string]string{"ViewSubscriptions": "allow", "EditSubscriptions": "deny"}),
			},
			{
				// Replace: whatever the configuration does not name is cleared.
				Config: hclServiceHookPermissions("replace = true", `ViewSubscriptions = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(servicehookPermissionsAccNode, "replace", "true"),
					checkServicehookPermissionsLive(servicehookPermissionsAccNode, map[string]string{"ViewSubscriptions": "allow", "EditSubscriptions": "notset"}),
				),
			},
			{
				Config:             hclServiceHookPermissions("replace = true", `ViewSubscriptions = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccServiceHookPermissions_validation(t *testing.T) {
	const projectID = "11111111-2222-3333-4444-555555555555"
	const principal = "vssgp.Uy0xLTktMTIzNDU2"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_servicehook_permissions" "test" {
  project_id  = %q
  principal   = %q
  permissions = { ViewSubscriptions = "maybe" }
}`, projectID, principal),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)allow.*deny.*notset`),
			},
		},
	})
}

// hclServiceHookPermissions sets the permissions of the shared fixture project's Readers
// group on the project's service hook token; extra holds more arguments of the resource.
func hclServiceHookPermissions(extra string, permissions ...string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.fixture.id
  name       = "Readers"
}

resource "betterado_servicehook_permissions" "acctest" {
  project_id = data.betterado_project.fixture.id
  principal  = data.betterado_group.readers.descriptor
  %[2]s
  permissions = {
    %[3]s
  }
}
`, SharedFixtureProjectName, extra, strings.Join(permissions, "\n    "))
}

// servicehookPermissionsLiveACE reads the ACE behind a servicehook_permissions resource
// straight from the API. The resource ID is "<acl token>/<principal>".
func servicehookPermissionsLiveACE(s *terraform.State, tfNode string) (*securityhelper.PrincipalACEDetails, string, string, error) {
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
	ns, err := securityhelper.NewSecurityNamespace(context.Background(), clients, securityhelper.SecurityNamespaceIDValues.ServiceHooks,
		func(_ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, "", "", err
	}
	details, err := ns.GetPrincipalACEDetails(principal)
	return details, token, principal, err
}

// checkServicehookPermissionsLive asserts, against the API and not against state, what
// the principal's ACE holds for each named action (allow, deny or notset).
func checkServicehookPermissionsLive(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// The service can answer a read from before the write for a few seconds, so the
		// assertion is retried for a bounded time (EventuallyGone retries any check that
		// returns an error until it returns nil).
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := servicehookPermissionsLiveACE(s, tfNode)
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
			servicehookPermissionsEvidenceOnce.Do(func() { captureServicehookPermissionsEvidence(token, details) })
			return nil
		})
	}
}

var servicehookPermissionsEvidenceOnce sync.Once

// captureServicehookPermissionsEvidence persists the real ACL GET as live evidence, once.
func captureServicehookPermissionsEvidence(token string, details *securityhelper.PrincipalACEDetails) {
	url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), servicehookPermissionsAccNamespace, token)
	_ = testutils.CaptureLiveEvidence("acceptance-resource-servicehook-permissions", url, details)
}

// checkServicehookPermissionsCleared is the CheckDestroy of the tests above: the resource
// clears what it managed, so the API must show every action it set as not set (or no ACL left).
func checkServicehookPermissionsCleared(tfNode string, actions ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := servicehookPermissionsLiveACE(s, tfNode)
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
