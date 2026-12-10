//go:build (all || resource_serviceendpoint_permissions) && !exclude_resource_serviceendpoint_permissions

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
	serviceendpointPermissionsAccNode      = "betterado_serviceendpoint_permissions.test"
	serviceendpointPermissionsAccNamespace = "49b48001-ca20-4adc-8111-5b60c903a50c"
)

// The tests below set permissions for the project's Readers group on the token of a
// service endpoint they create in the shared fixture project, so destroying the
// endpoint removes everything they wrote.

func TestAccServiceEndpointPermissions_lifecycle(t *testing.T) {
	endpointName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointPermissionsCleared(serviceendpointPermissionsAccNode, "Use", "Administer", "Create"),
		Steps: []resource.TestStep{
			{
				// Mixed letter case must not diff once applied (the service reports lower case).
				Config: hclServiceEndpointPermissionsEndpoint(endpointName, "", `Use        = "Allow"`, `Administer = "DENY"`, `Create     = "Allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(serviceendpointPermissionsAccNode, "id"),
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "replace", "true"),
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "permissions.%", "3"),
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "permissions.Use", "Allow"),
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "inherit_permissions", "true"),
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "effective_permissions.Use", "allow"),
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "effective_permissions.Administer", "deny"),
					resource.TestCheckResourceAttrSet(serviceendpointPermissionsAccNode, "inherited_permissions.%"),
					checkServiceEndpointPermissionsLive(serviceendpointPermissionsAccNode, map[string]string{
						"Use": "allow", "Administer": "deny", "Create": "allow",
					}),
				),
			},
			{
				// Idempotency: the same configuration plans empty.
				Config:             hclServiceEndpointPermissionsEndpoint(endpointName, "", `Use        = "Allow"`, `Administer = "DENY"`, `Create     = "Allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// In-place update: two values flip and Create is removed from the map.
				Config: hclServiceEndpointPermissionsEndpoint(endpointName, "", `Use        = "deny"`, `Administer = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "permissions.%", "2"),
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "permissions.Use", "deny"),
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "permissions.Administer", "allow"),
					resource.TestCheckNoResourceAttr(serviceendpointPermissionsAccNode, "permissions.Create"),
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "effective_permissions.Use", "deny"),
					checkServiceEndpointPermissionsLive(serviceendpointPermissionsAccNode, map[string]string{
						"Use": "deny", "Administer": "allow", "Create": "notset",
					}),
				),
			},
			{
				ResourceName:      serviceendpointPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             hclServiceEndpointPermissionsEndpoint(endpointName, "", `Use        = "deny"`, `Administer = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccServiceEndpointPermissions_replace(t *testing.T) {
	endpointName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServiceEndpointPermissionsCleared(serviceendpointPermissionsAccNode, "Use", "Administer"),
		Steps: []resource.TestStep{
			{
				Config: hclServiceEndpointPermissionsEndpoint(endpointName, "replace = false", `Use        = "allow"`, `Administer = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "replace", "false"),
					checkServiceEndpointPermissionsLive(serviceendpointPermissionsAccNode, map[string]string{"Use": "allow", "Administer": "deny"}),
				),
			},
			{
				// Merge: Administer is no longer named, so it is left as it is.
				Config: hclServiceEndpointPermissionsEndpoint(endpointName, "replace = false", `Use = "allow"`),
				Check:  checkServiceEndpointPermissionsLive(serviceendpointPermissionsAccNode, map[string]string{"Use": "allow", "Administer": "deny"}),
			},
			{
				// Replace: whatever the configuration does not name is cleared.
				Config: hclServiceEndpointPermissionsEndpoint(endpointName, "replace = true", `Use = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(serviceendpointPermissionsAccNode, "replace", "true"),
					checkServiceEndpointPermissionsLive(serviceendpointPermissionsAccNode, map[string]string{"Use": "allow", "Administer": "notset"}),
				),
			},
			{
				Config:             hclServiceEndpointPermissionsEndpoint(endpointName, "replace = true", `Use = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccServiceEndpointPermissions_validation(t *testing.T) {
	const projectID = "11111111-2222-3333-4444-555555555555"
	const principal = "vssgp.Uy0xLTktMTIzNDU2"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_serviceendpoint_permissions" "test" {
  project_id  = %q
  principal   = %q
  permissions = { Use = "maybe" }
}`, projectID, principal),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)allow.*deny.*notset`),
			},
		},
	})
}

// hclServiceEndpointPermissionsEndpoint is a service endpoint in the shared fixture
// project plus the permissions of its Readers group; extra holds more arguments of
// the resource.
func hclServiceEndpointPermissionsEndpoint(endpointName, extra string, permissions ...string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_serviceendpoint_dockerregistry" "test" {
  project_id            = data.betterado_project.fixture.id
  service_endpoint_name = %[2]q
  docker_email          = "test@email.com"
  docker_username       = "testuser"
  docker_password       = "secret"
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.fixture.id
  name       = "Readers"
}

resource "betterado_serviceendpoint_permissions" "test" {
  project_id         = data.betterado_project.fixture.id
  serviceendpoint_id = betterado_serviceendpoint_dockerregistry.test.id
  principal          = data.betterado_group.readers.id
  %[3]s
  permissions = {
    %[4]s
  }
}
`, SharedFixtureProjectName, endpointName, extra, strings.Join(permissions, "\n    "))
}

// serviceendpointPermissionsLiveACE reads the ACE behind a serviceendpoint_permissions
// resource straight from the API. The resource ID is "<acl token>/<principal>".
func serviceendpointPermissionsLiveACE(s *terraform.State, tfNode string) (*securityhelper.PrincipalACEDetails, string, string, error) {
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
	ns, err := securityhelper.NewSecurityNamespace(context.Background(), clients, securityhelper.SecurityNamespaceIDValues.ServiceEndpoints,
		func(_ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, "", "", err
	}
	details, err := ns.GetPrincipalACEDetails(principal)
	return details, token, principal, err
}

// checkServiceEndpointPermissionsLive asserts, against the API and not against state,
// what the principal's ACE holds for each named action (allow, deny or notset).
func checkServiceEndpointPermissionsLive(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// The service can answer a read from before the write for a few seconds, so the
		// assertion is retried for a bounded time (EventuallyGone retries any check that
		// returns an error until it returns nil).
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := serviceendpointPermissionsLiveACE(s, tfNode)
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
			serviceendpointPermissionsCaptureEvidence(token, details)
			return nil
		})
	}
}

var serviceendpointPermissionsEvidenceOnce sync.Once

// serviceendpointPermissionsCaptureEvidence persists the real ACL GET as live evidence, once.
func serviceendpointPermissionsCaptureEvidence(token string, details *securityhelper.PrincipalACEDetails) {
	serviceendpointPermissionsEvidenceOnce.Do(func() {
		url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), serviceendpointPermissionsAccNamespace, token)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-serviceendpoint-permissions", url, details)
	})
}

// checkServiceEndpointPermissionsCleared is the CheckDestroy of the tests above: the
// resource clears what it managed, so the API must show every action it set as not
// set (or no ACL left).
func checkServiceEndpointPermissionsCleared(tfNode string, actions ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := serviceendpointPermissionsLiveACE(s, tfNode)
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
