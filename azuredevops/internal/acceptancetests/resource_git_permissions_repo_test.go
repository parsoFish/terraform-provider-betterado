//go:build (all || resource_git_permissions) && !exclude_resource_git_permissions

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
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	gitPermissionsAccNode      = "betterado_git_permissions.test"
	gitPermissionsAccNamespace = "2e9eb7ed-3c0a-47d4-87c1-0ffdd275fd87"
)

// The tests below set permissions for the project's Readers group on the token of a
// repository they create in the shared fixture project, so destroying the repository
// removes everything they wrote.

func TestAccGitPermissions_lifecycle(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPermissionsCleared(gitPermissionsAccNode, "CreateTag", "ManageNote", "ForcePush"),
		Steps: []resource.TestStep{
			{
				// Mixed letter case must not diff once applied (the service reports lower case).
				Config: hclGitPermissionsRepo(repoName, "", `CreateTag  = "Allow"`, `ManageNote = "DENY"`, `ForcePush  = "Allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(gitPermissionsAccNode, "id"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "replace", "true"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "permissions.%", "3"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "permissions.CreateTag", "Allow"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "inherit_permissions", "true"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "effective_permissions.CreateTag", "allow"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "effective_permissions.ManageNote", "deny"),
					resource.TestCheckResourceAttrSet(gitPermissionsAccNode, "inherited_permissions.%"),
					checkGitPermissionsLive(gitPermissionsAccNode, map[string]string{
						"CreateTag": "allow", "ManageNote": "deny", "ForcePush": "allow",
					}),
				),
			},
			{
				// Idempotency: the same configuration plans empty.
				Config:             hclGitPermissionsRepo(repoName, "", `CreateTag  = "Allow"`, `ManageNote = "DENY"`, `ForcePush  = "Allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// In-place update: two values flip and ForcePush is removed from the map.
				Config: hclGitPermissionsRepo(repoName, "", `CreateTag  = "deny"`, `ManageNote = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "permissions.%", "2"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "permissions.CreateTag", "deny"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "permissions.ManageNote", "allow"),
					resource.TestCheckNoResourceAttr(gitPermissionsAccNode, "permissions.ForcePush"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "effective_permissions.CreateTag", "deny"),
					checkGitPermissionsLive(gitPermissionsAccNode, map[string]string{
						"CreateTag": "deny", "ManageNote": "allow", "ForcePush": "notset",
					}),
				),
			},
			{
				ResourceName:      gitPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             hclGitPermissionsRepo(repoName, "", `CreateTag  = "deny"`, `ManageNote = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitPermissions_replace(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPermissionsCleared(gitPermissionsAccNode, "CreateTag", "ManageNote"),
		Steps: []resource.TestStep{
			{
				Config: hclGitPermissionsRepo(repoName, "replace = false", `CreateTag  = "allow"`, `ManageNote = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "replace", "false"),
					checkGitPermissionsLive(gitPermissionsAccNode, map[string]string{"CreateTag": "allow", "ManageNote": "deny"}),
				),
			},
			{
				// Merge: ManageNote is no longer named, so it is left as it is.
				Config: hclGitPermissionsRepo(repoName, "replace = false", `CreateTag = "allow"`),
				Check:  checkGitPermissionsLive(gitPermissionsAccNode, map[string]string{"CreateTag": "allow", "ManageNote": "deny"}),
			},
			{
				// Replace: whatever the configuration does not name is cleared.
				Config: hclGitPermissionsRepo(repoName, "replace = true", `CreateTag = "allow"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "replace", "true"),
					checkGitPermissionsLive(gitPermissionsAccNode, map[string]string{"CreateTag": "allow", "ManageNote": "notset"}),
				),
			},
			{
				Config:             hclGitPermissionsRepo(repoName, "replace = true", `CreateTag = "allow"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitPermissions_branch(t *testing.T) {
	repoName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitPermissionsCleared(gitPermissionsAccNode, "ForcePush"),
		Steps: []resource.TestStep{
			{
				Config: hclGitPermissionsRepo(repoName, `branch_name = "master"`, `ForcePush = "deny"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "branch_name", "master"),
					resource.TestCheckResourceAttr(gitPermissionsAccNode, "permissions.ForcePush", "deny"),
					checkGitPermissionsLive(gitPermissionsAccNode, map[string]string{"ForcePush": "deny"}),
				),
			},
			{
				ResourceName:      gitPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             hclGitPermissionsRepo(repoName, `branch_name = "master"`, `ForcePush = "deny"`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// The same branch written with its refs/heads/ prefix is the same token:
				// an update in place, never a replacement.
				Config: hclGitPermissionsRepo(repoName, `branch_name = "refs/heads/master"`, `ForcePush = "deny"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(gitPermissionsAccNode, plancheck.ResourceActionUpdate),
					},
				},
				Check: checkGitPermissionsLive(gitPermissionsAccNode, map[string]string{"ForcePush": "deny"}),
			},
		},
	})
}

func TestAccGitPermissions_validation(t *testing.T) {
	const projectID = "11111111-2222-3333-4444-555555555555"
	const principal = "vssgp.Uy0xLTktMTIzNDU2"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "betterado_git_permissions" "test" {
  project_id  = %q
  principal   = %q
  branch_name = "master"
  permissions = { CreateTag = "allow" }
}`, projectID, principal),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)repository_id`),
			},
			{
				Config: fmt.Sprintf(`
resource "betterado_git_permissions" "test" {
  project_id  = %q
  principal   = %q
  permissions = { CreateTag = "maybe" }
}`, projectID, principal),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)allow.*deny.*notset`),
			},
		},
	})
}

// hclGitPermissionsRepo is a repository in the shared fixture project plus the
// permissions of its Readers group; extra holds more arguments of the resource.
func hclGitPermissionsRepo(repoName, extra string, permissions ...string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.fixture.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.fixture.id
  name       = "Readers"
}

resource "betterado_git_permissions" "test" {
  project_id    = data.betterado_project.fixture.id
  repository_id = betterado_git_repository.test.id
  principal     = data.betterado_group.readers.id
  %[3]s
  permissions = {
    %[4]s
  }
}
`, SharedFixtureProjectName, repoName, extra, strings.Join(permissions, "\n    "))
}

// gitPermissionsLiveACE reads the ACE behind a git_permissions resource straight from
// the API. The resource ID is "<acl token>/<principal>".
func gitPermissionsLiveACE(s *terraform.State, tfNode string) (*securityhelper.PrincipalACEDetails, string, string, error) {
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
	ns, err := securityhelper.NewSecurityNamespace(context.Background(), clients, securityhelper.SecurityNamespaceIDValues.GitRepositories,
		func(_ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, "", "", err
	}
	details, err := ns.GetPrincipalACEDetails(principal)
	return details, token, principal, err
}

// checkGitPermissionsLive asserts, against the API and not against state, what the
// principal's ACE holds for each named action (allow, deny or notset).
func checkGitPermissionsLive(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		// The service can answer a read from before the write for a few seconds, so the
		// assertion is retried for a bounded time (EventuallyGone retries any check that
		// returns an error until it returns nil).
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := gitPermissionsLiveACE(s, tfNode)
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
			captureGitPermissionsEvidence(token, principal, details)
			return nil
		})
	}
}

// captureGitPermissionsEvidence persists the real ACL GET as live evidence, once.
func captureGitPermissionsEvidence(token, _ string, details *securityhelper.PrincipalACEDetails) {
	gitPermissionsEvidenceOnce.Do(func() { captureGitPermissionsEvidenceNow(token, details) })
}

var gitPermissionsEvidenceOnce sync.Once

func captureGitPermissionsEvidenceNow(token string, details *securityhelper.PrincipalACEDetails) {
	url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true",
		strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), gitPermissionsAccNamespace, token)
	_ = testutils.CaptureLiveEvidence("acceptance-resource-git-permissions", url, details)
}

// checkGitPermissionsCleared is the CheckDestroy of the tests above: the resource clears
// what it managed, so the API must show every action it set as not set (or no ACL left).
func checkGitPermissionsCleared(tfNode string, actions ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			details, token, principal, err := gitPermissionsLiveACE(s, tfNode)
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
