//go:build (all || resource_workitemtrackingprocess_process_permissions) && !exclude_resource_workitemtrackingprocess_process_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	witProcessPermissionsAccNode      = "betterado_workitemtrackingprocess_process_permissions.test"
	witProcessPermissionsAccNamespace = "2dab47f9-bd70-49ed-9bd5-8eb051e59c02"
)

// The tests below set permissions for the shared project's Readers group on the token of
// a process they create, so destroying the process removes everything they wrote. The
// system process test writes to the Agile token and clears what it wrote on destroy.

// This test and the system process test run one after the other (resource.Test, not ParallelTest). A process
// inherits the Readers group's permissions from the Agile system process, and the system process test sets
// Create on that token and clears it again: run side by side, the effective and inherited Create of the
// process here is "allow" while that entry stands and "notset" once it is cleared, so a read after the
// import differs from the state the apply left.
func TestAccWorkitemtrackingprocessProcessPermissions_SetPermissions_InheritedProcess(t *testing.T) {
	processName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				// Mixed letter case must not diff once applied (the service reports lower case).
				Config: hclWitProcessPermissions(processName, "", `Edit = "Allow"`, `Delete = "DENY"`, `AdministerProcessPermissions = "Allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(witProcessPermissionsAccNode, "id"),
					resource.TestCheckResourceAttrSet(witProcessPermissionsAccNode, "process_id"),
					resource.TestCheckResourceAttrSet(witProcessPermissionsAccNode, "principal"),
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "replace", "true"),
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "permissions.%", "3"),
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "permissions.Edit", "Allow"),
					resource.TestCheckResourceAttrSet(witProcessPermissionsAccNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "effective_permissions.Edit", "allow"),
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "effective_permissions.Delete", "deny"),
					resource.TestCheckResourceAttrSet(witProcessPermissionsAccNode, "inherited_permissions.%"),
					checkWitProcessPermissionsLive(witProcessPermissionsAccNode, map[string]string{
						"Edit": "allow", "Delete": "deny", "AdministerProcessPermissions": "allow",
					}),
				),
			},
			{
				// Idempotency: the same configuration plans empty.
				Config:             hclWitProcessPermissions(processName, "", `Edit = "Allow"`, `Delete = "DENY"`, `AdministerProcessPermissions = "Allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// In-place update: two values flip and a key is removed from the map.
				Config: hclWitProcessPermissions(processName, "", `Edit = "deny"`, `Delete = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "permissions.%", "2"),
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "permissions.Edit", "deny"),
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "permissions.Delete", "allow"),
					resource.TestCheckNoResourceAttr(witProcessPermissionsAccNode, "permissions.AdministerProcessPermissions"),
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "effective_permissions.Edit", "deny"),
					checkWitProcessPermissionsLive(witProcessPermissionsAccNode, map[string]string{
						"Edit": "deny", "Delete": "allow", "AdministerProcessPermissions": "notset",
					}),
				),
			},
			{
				ResourceName:      witProcessPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             hclWitProcessPermissions(processName, "", `Edit = "deny"`, `Delete = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// It writes to the Agile system process, which every process built on it inherits from: serial, see the
// inherited process test above.
func TestAccWorkitemtrackingprocessProcessPermissions_SetPermissions_SystemProcess(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkWitProcessPermissionsCleared(witProcessPermissionsAccNode, "Create"),
		Steps: []resource.TestStep{
			{
				Config: hclWitProcessPermissionsSystem(`Create = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "process_id", agileSystemProcessTypeId),
					resource.TestCheckResourceAttrSet(witProcessPermissionsAccNode, "principal"),
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "permissions.%", "1"),
					resource.TestMatchResourceAttr(witProcessPermissionsAccNode, "id", regexp.MustCompile(`^\$PROCESS:`+agileSystemProcessTypeId+`:/.+`)),
					checkWitProcessPermissionsLive(witProcessPermissionsAccNode, map[string]string{"Create": "allow"}),
				),
			},
			{
				Config:             hclWitProcessPermissionsSystem(`Create = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      witProcessPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             hclWitProcessPermissionsSystem(`Create = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccWorkitemtrackingprocessProcessPermissions_replace(t *testing.T) {
	processName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclWitProcessPermissions(processName, "replace = false", `Edit = "allow"`, `Delete = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "replace", "false"),
					checkWitProcessPermissionsLive(witProcessPermissionsAccNode, map[string]string{"Edit": "allow", "Delete": "deny"}),
				),
			},
			{
				// Merge: Delete is no longer named, so it is left as it is.
				Config: hclWitProcessPermissions(processName, "replace = false", `Edit = "allow"`),
				Check:  checkWitProcessPermissionsLive(witProcessPermissionsAccNode, map[string]string{"Edit": "allow", "Delete": "deny"}),
			},
			{
				// Replace: whatever the configuration does not name is cleared.
				Config: hclWitProcessPermissions(processName, "replace = true", `Edit = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(witProcessPermissionsAccNode, "replace", "true"),
					checkWitProcessPermissionsLive(witProcessPermissionsAccNode, map[string]string{"Edit": "allow", "Delete": "notset"}),
				),
			},
			{
				Config:             hclWitProcessPermissions(processName, "replace = true", `Edit = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// A process deleted outside Terraform takes its ACL with it: the next refresh drops the
// permissions from state (it used to fail on the process lookup) and the same
// configuration then applies again.
func TestAccWorkitemtrackingprocessProcessPermissions_processDeletedOutOfBand(t *testing.T) {
	processName := testutils.GenerateResourceName()
	var processID string
	config := hclWitProcessPermissions(processName, "", `Edit = "allow"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProcessDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkWitProcessPermissionsLive(witProcessPermissionsAccNode, map[string]string{"Edit": "allow"}),
					func(s *terraform.State) error {
						processID = s.RootModule().Resources[witProcessPermissionsAccNode].Primary.Attributes["process_id"]
						return nil
					},
				),
			},
			{
				PreConfig:          func() { deleteWitProcessOutOfBand(t, processID) },
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  checkWitProcessPermissionsLive(witProcessPermissionsAccNode, map[string]string{"Edit": "allow"}),
			},
		},
	})
}

func TestAccWorkitemtrackingprocessProcessPermissions_validation(t *testing.T) {
	const principal = "vssgp.Uy0xLTktMTIzNDU2"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process_permissions" "test" {
  process_id  = %q
  principal   = %q
  permissions = { Edit = "maybe" }
}`, agileSystemProcessTypeId, principal),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)allow.*deny.*notset`),
			},
			{
				Config: fmt.Sprintf(`
resource "betterado_workitemtrackingprocess_process_permissions" "test" {
  process_id  = "not-a-uuid"
  principal   = %q
  permissions = { Edit = "allow" }
}`, principal),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"process_id"\s+is\s+not\s+a\s+UUID`),
			},
		},
	})
}

// hclWitProcessPermissions is a custom process plus the permissions of the shared
// project's Readers group on it; extra holds more arguments of the resource.
func hclWitProcessPermissions(processName, extra string, permissions ...string) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_workitemtrackingprocess_process" "test" {
  name                   = %[2]q
  parent_process_type_id = %[3]q
}

resource "betterado_workitemtrackingprocess_process_permissions" "test" {
  process_id = betterado_workitemtrackingprocess_process.test.id
  principal  = data.betterado_group.readers.descriptor
  %[4]s
  permissions = {
    %[5]s
  }
}
`, hclWitProcessPermissionsReaders(), processName, agileSystemProcessTypeId, extra, strings.Join(permissions, "\n    "))
}

// hclWitProcessPermissionsSystem sets permissions of the Readers group on the Agile system process.
func hclWitProcessPermissionsSystem(permissions ...string) string {
	return fmt.Sprintf(`
%[1]s

resource "betterado_workitemtrackingprocess_process_permissions" "test" {
  process_id = %[2]q
  principal  = data.betterado_group.readers.descriptor
  permissions = {
    %[3]s
  }
}
`, hclWitProcessPermissionsReaders(), agileSystemProcessTypeId, strings.Join(permissions, "\n    "))
}

func hclWitProcessPermissionsReaders() string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.fixture.id
  name       = "Readers"
}
`, SharedFixtureProjectName)
}

// deleteWitProcessOutOfBand deletes a process the test created and waits until the
// service stops serving it.
func deleteWitProcessOutOfBand(t *testing.T, processID string) {
	t.Helper()
	id, err := uuid.Parse(processID)
	if err != nil {
		t.Fatalf("process id %q from state: %v", processID, err)
	}
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("build direct client: %v", err)
	}
	if err := clients.WorkItemTrackingProcessClient.DeleteProcessById(context.Background(), workitemtrackingprocess.DeleteProcessByIdArgs{ProcessTypeId: &id}); err != nil {
		t.Fatalf("deleting process %s out of band: %v", processID, err)
	}
	gone := testutils.EventuallyGone(func() error {
		_, err := clients.WorkItemTrackingProcessClient.GetProcessByItsId(context.Background(), workitemtrackingprocess.GetProcessByItsIdArgs{ProcessTypeId: &id})
		if utils.ResponseWasNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("process %s is still served", processID)
	})
	if gone != nil {
		t.Fatalf("%v", gone)
	}
}

// witProcessPermissionsLiveACE reads the ACE behind a process permissions resource straight
// from the API. The resource ID is "<acl token>/<principal>".
func witProcessPermissionsLiveACE(s *terraform.State, tfNode string) (*securityhelper.PrincipalACEDetails, string, string, error) {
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
	ns, err := securityhelper.NewSecurityNamespace(context.Background(), clients, securityhelper.SecurityNamespaceIDValues.Process,
		func(_ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, "", "", err
	}
	details, err := ns.GetPrincipalACEDetails(principal)
	return details, token, principal, err
}

// checkWitProcessPermissionsLive asserts, against the API and not against state, what the
// principal's ACE holds for each named action (allow, deny or notset).
func checkWitProcessPermissionsLive(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// The service can answer a read from before the write for a few seconds, so the
		// assertion is retried for a bounded time (EventuallyGone retries any check that
		// returns an error until it returns nil).
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := witProcessPermissionsLiveACE(s, tfNode)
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
			witProcessPermissionsEvidence(token, details)
			return nil
		})
	}
}

var witProcessPermissionsEvidenceOnce sync.Once

// witProcessPermissionsEvidence persists the real ACL GET as live evidence, once.
func witProcessPermissionsEvidence(token string, details *securityhelper.PrincipalACEDetails) {
	witProcessPermissionsEvidenceOnce.Do(func() {
		url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), witProcessPermissionsAccNamespace, token)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitemtrackingprocess-process-permissions", url, details)
	})
}

// checkWitProcessPermissionsCleared is the CheckDestroy of the tests that write to a system
// process: the resource clears what it managed, so the API must show every action it set as
// not set (or no ACL left).
func checkWitProcessPermissionsCleared(tfNode string, actions ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := witProcessPermissionsLiveACE(s, tfNode)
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
