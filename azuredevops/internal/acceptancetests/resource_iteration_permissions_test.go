//go:build (all || resource_iteration_permissions) && !exclude_resource_iteration_permissions

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/datahelper"
)

const (
	iterationPermissionsAccNode     = "betterado_iteration_permissions.test"
	iterationPermissionsAccRootNode = "betterado_iteration_permissions.root-permissions"
	iterationPermissionsAccDataNode = "data.betterado_iteration_permissions.test"
	iterationPermissionsAccTrimPath = `trimprefix(betterado_iteration.test.full_path, "/")`
)

func iterationPermissionsAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// iterationPermissionsAccTokenAndPrincipal splits the resource ID "<acl token>/<principal>".
func iterationPermissionsAccTokenAndPrincipal(attrs map[string]string) (token, principal string, err error) {
	id := attrs["id"]
	i := strings.LastIndex(id, "/")
	if i <= 0 {
		return "", "", fmt.Errorf("id %q is not <acl token>/<principal>", id)
	}
	return id[:i], id[i+1:], nil
}

// iterationPermissionsAccDetails reads the ACE the API holds for the principal on the
// token behind a resource in state.
func iterationPermissionsAccDetails(attrs map[string]string) (*securityhelper.PrincipalACEDetails, string, error) {
	token, principal, err := iterationPermissionsAccTokenAndPrincipal(attrs)
	if err != nil {
		return nil, "", err
	}
	clients, err := iterationPermissionsAccClient()
	if err != nil {
		return nil, "", fmt.Errorf("building ADO client: %w", err)
	}
	sn, err := securityhelper.NewSecurityNamespace(context.Background(), clients, securityhelper.SecurityNamespaceIDValues.Iteration,
		func(_ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, "", err
	}
	details, err := sn.GetPrincipalACEDetails(principal)
	return details, token, err
}

// checkIterationPermissionsLive asserts the ACE the API holds for the principal shows
// each action as allow, deny or notset, and records the raw ACL once as evidence.
func checkIterationPermissionsLive(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		// The service is eventually consistent: a read right after a write can still
		// serve the previous ACE, so the assertion retries until it holds.
		var token string
		err := testutils.EventuallyGone(func() error {
			details, tok, err := iterationPermissionsAccDetails(res.Primary.Attributes)
			if err != nil {
				return err
			}
			token = tok
			for action, perm := range want {
				if got := string(details.Explicit[securityhelper.ActionName(action)]); got != perm {
					return fmt.Errorf("live permission %s is %q, want %q", action, got, perm)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		clients, err := iterationPermissionsAccClient()
		if err != nil {
			return err
		}
		nsID := securityhelper.SecurityNamespaceIDValues.Iteration
		nsUUID := uuid.UUID(nsID)
		acl, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
			SecurityNamespaceId: &nsUUID,
			Token:               &token,
			IncludeExtendedInfo: converter.Bool(true),
		})
		if err == nil {
			url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true&api-version=7.1",
				strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), nsUUID, token)
			_ = testutils.CaptureLiveEvidence("acceptance-resource-iteration-permissions", url, acl)
		}
		return nil
	}
}

// checkIterationPermissionsDestroyed asserts no betterado_iteration_permissions in state still
// has an ACE with permissions set for its principal on its token.
func checkIterationPermissionsDestroyed(s *terraform.State) error {
	clients, err := iterationPermissionsAccClient()
	if err != nil {
		return fmt.Errorf("building ADO client: %w", err)
	}
	nsUUID := uuid.UUID(securityhelper.SecurityNamespaceIDValues.Iteration)
	for address, res := range s.RootModule().Resources {
		if res.Type != "betterado_iteration_permissions" || strings.HasPrefix(address, "data.") {
			continue
		}
		token, principal, err := iterationPermissionsAccTokenAndPrincipal(res.Primary.Attributes)
		if err != nil {
			return err
		}
		err = testutils.EventuallyGone(func() error {
			ids, idErr := clients.IdentityClient.ReadIdentities(context.Background(), identity.ReadIdentitiesArgs{SubjectDescriptors: converter.String(principal)})
			if idErr != nil {
				return fmt.Errorf("resolving principal %s: %w", principal, idErr)
			}
			if ids == nil || len(*ids) == 0 || (*ids)[0].Descriptor == nil {
				return nil
			}
			acl, aclErr := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
				SecurityNamespaceId: &nsUUID,
				Token:               &token,
				Descriptors:         (*ids)[0].Descriptor,
			})
			if aclErr != nil {
				if utils.ResponseWasNotFound(aclErr) {
					return nil
				}
				return fmt.Errorf("querying ACL of %s: %w", token, aclErr)
			}
			if acl == nil {
				return nil
			}
			for _, list := range *acl {
				if list.AcesDictionary == nil {
					continue
				}
				for _, ace := range *list.AcesDictionary {
					if (ace.Allow != nil && *ace.Allow != 0) || (ace.Deny != nil && *ace.Deny != 0) {
						return fmt.Errorf("%s: principal %s still has an ACE (allow %d, deny %d) on %s", address, principal, converter.ToInt(ace.Allow, 0), converter.ToInt(ace.Deny, 0), token)
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// iterationPermissionsAccDeleteIterationByName deletes a root-level iteration of the shared fixture
// project straight through the API, the way an administrator would outside Terraform.
// It only ever deletes the iteration whose generated name the test passes in.
func iterationPermissionsAccDeleteIterationByName(t *testing.T, iterationName string) {
	t.Helper()
	clients, err := iterationPermissionsAccClient()
	if err != nil {
		t.Fatalf("building ADO client: %v", err)
	}
	projectName := SharedFixtureProjectName
	project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{ProjectId: &projectName})
	if err != nil || project == nil || project.Id == nil {
		t.Fatalf("reading the shared project: %v", err)
	}
	projectID := project.Id.String()
	structure := workitemtracking.TreeStructureGroupValues.Iterations
	depth := 0
	root, err := clients.WorkItemTrackingClient.GetClassificationNode(context.Background(), workitemtracking.GetClassificationNodeArgs{
		Project: &projectID, StructureGroup: &structure, Depth: &depth,
	})
	if err != nil {
		t.Fatalf("reading the root iteration: %v", err)
	}
	if err := clients.WorkItemTrackingClient.DeleteClassificationNode(context.Background(), workitemtracking.DeleteClassificationNodeArgs{
		Project: &projectID, StructureGroup: &structure, Path: &iterationName, ReclassifyId: root.Id,
	}); err != nil {
		t.Fatalf("deleting iteration %q outside Terraform: %v", iterationName, err)
	}
}

func iterationPermissionsAccImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		parts := []string{rs.Primary.Attributes["project_id"]}
		if p := rs.Primary.Attributes["path"]; p != "" {
			parts = append(parts, p)
		}
		return strings.Join(append(parts, rs.Primary.Attributes["principal"]), "/"), nil
	}
}

// hclIterationPermissionsShared is an iteration node in the shared fixture project and the
// project's Readers group, which the tests set permissions for on that node.
func hclIterationPermissionsShared(iterationName string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.shared.id
  name       = "Readers"
}

resource "betterado_iteration" "test" {
  project_id = data.betterado_project.shared.id
  name       = %q
}
`, SharedFixtureProjectName, iterationName)
}

// hclIterationPermissionsOnNode manages permissions of Readers on the test iteration node.
func hclIterationPermissionsOnNode(iterationName, extraArgs string, permissions ...string) string {
	return hclIterationPermissionsShared(iterationName) + fmt.Sprintf(`
resource "betterado_iteration_permissions" "test" {
  project_id = data.betterado_project.shared.id
  path       = %s
  principal  = data.betterado_group.readers.descriptor
  %s
  permissions = {
    %s
  }
}
`, iterationPermissionsAccTrimPath, extraArgs, strings.Join(permissions, "\n    "))
}

func TestAccIterationPermissions_SetPermissions(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	config := hclIterationPermissions(projectName, map[string]map[string]string{
		"root": {
			"CREATE_CHILDREN": "Deny",
			"GENERIC_READ":    "NotSet",
			"DELETE":          "Deny",
			"GENERIC_WRITE":   "Deny",
		},
		"iteration": {
			"CREATE_CHILDREN": "Allow",
			"GENERIC_READ":    "NotSet",
			"DELETE":          "Allow",
		},
	})
	tfNodeRoot := iterationPermissionsAccRootNode
	tfNodeIteration := "betterado_iteration_permissions.iteration-permissions"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProjectDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckProjectExists(projectName),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckResourceAttr(tfNodeRoot, "path", ""),
					resource.TestCheckResourceAttr(tfNodeRoot, "replace", "true"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "4"),
					// the letter case of the configuration is kept
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.CREATE_CHILDREN", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.GENERIC_READ", "NotSet"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.DELETE", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.GENERIC_WRITE", "Deny"),
					// what the service reports back
					resource.TestCheckResourceAttrSet(tfNodeRoot, "inherit_permissions"),
					resource.TestCheckResourceAttr(tfNodeRoot, "effective_permissions.DELETE", "deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "effective_permissions.CREATE_CHILDREN", "deny"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "inherited_permissions.%"),
					checkIterationPermissionsLive(tfNodeRoot, map[string]string{
						"CREATE_CHILDREN": "deny", "GENERIC_READ": "notset", "DELETE": "deny", "GENERIC_WRITE": "deny",
					}),
					// the project's default iteration node carries its own ACE
					resource.TestCheckResourceAttr(tfNodeIteration, "path", "Iteration 1"),
					resource.TestCheckResourceAttr(tfNodeIteration, "permissions.CREATE_CHILDREN", "Allow"),
					resource.TestCheckResourceAttr(tfNodeIteration, "permissions.DELETE", "Allow"),
					checkIterationPermissionsLive(tfNodeIteration, map[string]string{
						"CREATE_CHILDREN": "allow", "GENERIC_READ": "notset", "DELETE": "allow",
					}),
				),
			},
			// Idempotency: the configured letter case must not diff against what is read back.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<project id>/<principal>": every permission the ACE sets is adopted.
			{
				ResourceName:      tfNodeRoot,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: iterationPermissionsAccImportID(tfNodeRoot),
				// the configured letter case and the not set entries are not recoverable from the service
				ImportStateVerifyIgnore: []string{"permissions"},
			},
		},
	})
}

func TestAccIterationPermissions_UpdatePermissions(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	config1 := hclIterationPermissions(projectName, map[string]map[string]string{
		"root": {
			"CREATE_CHILDREN": "Deny",
			"GENERIC_READ":    "NotSet",
			"DELETE":          "Deny",
			"GENERIC_WRITE":   "Deny",
		},
	})
	config2 := hclIterationPermissions(projectName, map[string]map[string]string{
		"root": {
			"CREATE_CHILDREN": "Deny",
			"GENERIC_READ":    "Allow",
			"DELETE":          "Deny",
			"GENERIC_WRITE":   "Deny",
		},
	})
	tfNodeRoot := iterationPermissionsAccRootNode

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             testutils.CheckProjectDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckProjectExists(projectName),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "project_id"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "principal"),
					resource.TestCheckResourceAttr(tfNodeRoot, "path", ""),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "4"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.CREATE_CHILDREN", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.GENERIC_READ", "NotSet"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.DELETE", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.GENERIC_WRITE", "Deny"),
				),
			},
			{
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					testutils.CheckProjectExists(projectName),
					resource.TestCheckResourceAttr(tfNodeRoot, "path", ""),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.%", "4"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.CREATE_CHILDREN", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.GENERIC_READ", "Allow"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.DELETE", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.GENERIC_WRITE", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "effective_permissions.GENERIC_READ", "allow"),
					checkIterationPermissionsLive(tfNodeRoot, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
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

// TestAccIterationPermissions_childIteration sets permissions on an iteration under the shared
// project's root: read-back of the ACL details, idempotency, an update, an import
// and the destroy check against the API.
func TestAccIterationPermissions_childIteration(t *testing.T) {
	iterationName := testutils.GenerateResourceName()
	config1 := hclIterationPermissionsOnNode(iterationName, "", `GENERIC_READ = "Allow"`, `DELETE = "DENY"`)
	config2 := hclIterationPermissionsOnNode(iterationName, "", `GENERIC_READ = "deny"`, `GENERIC_WRITE = "allow"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIterationPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(iterationPermissionsAccNode, "project_id", "data.betterado_project.shared", "id"),
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "path", iterationName),
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "replace", "true"),
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "permissions.GENERIC_READ", "Allow"),
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "permissions.DELETE", "DENY"),
					resource.TestCheckResourceAttrSet(iterationPermissionsAccNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "effective_permissions.GENERIC_READ", "allow"),
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "effective_permissions.DELETE", "deny"),
					resource.TestCheckResourceAttrSet(iterationPermissionsAccNode, "inherited_permissions.GENERIC_READ"),
					checkIterationPermissionsLive(iterationPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny", "GENERIC_WRITE": "notset"}),
				),
			},
			{
				Config:             config1,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "permissions.GENERIC_READ", "deny"),
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "permissions.GENERIC_WRITE", "allow"),
					resource.TestCheckNoResourceAttr(iterationPermissionsAccNode, "permissions.DELETE"),
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "effective_permissions.GENERIC_WRITE", "allow"),
					// replace is on: the DELETE the configuration no longer names is cleared
					checkIterationPermissionsLive(iterationPermissionsAccNode, map[string]string{"GENERIC_READ": "deny", "GENERIC_WRITE": "allow", "DELETE": "notset"}),
				),
			},
			{
				ResourceName:      iterationPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: iterationPermissionsAccImportID(iterationPermissionsAccNode),
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             config2,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccIterationPermissions_replaceFlag proves the merge path keeps permissions the
// configuration does not name and that flipping replace on clears them.
func TestAccIterationPermissions_replaceFlag(t *testing.T) {
	iterationName := testutils.GenerateResourceName()
	both := hclIterationPermissionsOnNode(iterationName, "", `GENERIC_READ = "allow"`, `DELETE = "deny"`)
	merge := hclIterationPermissionsOnNode(iterationName, "replace = false", `GENERIC_READ = "allow"`)
	mergeAdd := hclIterationPermissionsOnNode(iterationName, "replace = false", `GENERIC_READ = "allow"`, `GENERIC_WRITE = "deny"`)
	replace := hclIterationPermissionsOnNode(iterationName, "replace = true", `GENERIC_READ = "allow"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIterationPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: both,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "replace", "true"),
					checkIterationPermissionsLive(iterationPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
				),
			},
			{
				// merge: DELETE is no longer named but stays denied
				Config: merge,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "replace", "false"),
					checkIterationPermissionsLive(iterationPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
				),
			},
			{
				Config: mergeAdd,
				Check: checkIterationPermissionsLive(iterationPermissionsAccNode,
					map[string]string{"GENERIC_READ": "allow", "GENERIC_WRITE": "deny", "DELETE": "deny"}),
			},
			{
				Config:             mergeAdd,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// back to replace: everything the configuration does not name is cleared
				Config: replace,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(iterationPermissionsAccNode, "replace", "true"),
					checkIterationPermissionsLive(iterationPermissionsAccNode,
						map[string]string{"GENERIC_READ": "allow", "GENERIC_WRITE": "notset", "DELETE": "notset"}),
				),
			},
			{
				Config:             replace,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccIterationPermissions_iterationDeletedOutsideTerraform: the iteration is deleted behind
// Terraform's back. Refresh must drop the permissions from state instead of
// failing, and the configuration must apply again afterwards.
func TestAccIterationPermissions_iterationDeletedOutsideTerraform(t *testing.T) {
	iterationName := testutils.GenerateResourceName()
	config := hclIterationPermissionsOnNode(iterationName, "", `GENERIC_READ = "allow"`, `DELETE = "deny"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIterationPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  checkIterationPermissionsLive(iterationPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
			},
			{
				PreConfig:          func() { iterationPermissionsAccDeleteIterationByName(t, iterationName) },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  checkIterationPermissionsLive(iterationPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
			},
		},
	})
}

func TestAccIterationPermissions_invalidPermissionValue(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_iteration_permissions" "test" {
  project_id  = "00000000-0000-0000-0000-000000000000"
  principal   = "vssgp.Uy0xLTktMTIzNDU2"
  permissions = { GENERIC_READ = "maybe" }
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)allow.*deny.*notset`),
			},
		},
	})
}

func TestAccIterationPermissionsDataSource_basic(t *testing.T) {
	iterationName := testutils.GenerateResourceName()
	resourceOnly := hclIterationPermissionsOnNode(iterationName, "", `GENERIC_READ = "allow"`, `DELETE = "deny"`)
	config := resourceOnly + `
data "betterado_iteration_permissions" "test" {
  project_id = data.betterado_project.shared.id
  path       = betterado_iteration_permissions.test.path
  principal  = data.betterado_group.readers.descriptor
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkIterationPermissionsDestroyed,
		Steps: []resource.TestStep{
			// The permissions are written first: the data source is added in a later step,
			// because the service can serve the previous ACE for a moment after a write.
			{
				Config: resourceOnly,
				Check:  checkIterationPermissionsLive(iterationPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
			},
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(iterationPermissionsAccDataNode, "id", iterationPermissionsAccNode, "id"),
					resource.TestCheckResourceAttr(iterationPermissionsAccDataNode, "path", iterationName),
					resource.TestCheckResourceAttr(iterationPermissionsAccDataNode, "permissions.GENERIC_READ", "allow"),
					resource.TestCheckResourceAttr(iterationPermissionsAccDataNode, "permissions.DELETE", "deny"),
					resource.TestCheckResourceAttr(iterationPermissionsAccDataNode, "permissions.GENERIC_WRITE", "notset"),
					resource.TestCheckResourceAttrSet(iterationPermissionsAccDataNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(iterationPermissionsAccDataNode, "effective_permissions.GENERIC_READ", "allow"),
					resource.TestCheckResourceAttr(iterationPermissionsAccDataNode, "effective_permissions.DELETE", "deny"),
					resource.TestCheckResourceAttrSet(iterationPermissionsAccDataNode, "inherited_permissions.GENERIC_READ"),
				),
			},
		},
	})
}

func hclIterationPermissions(projectName string, permissions map[string]map[string]string) string {
	rootPermissions := datahelper.JoinMap(permissions["root"], "=", "\n")
	iterationNode := ""
	if len(permissions["iteration"]) > 0 {
		iterationNode = fmt.Sprintf(`
resource "betterado_iteration_permissions" "iteration-permissions" {
  project_id = betterado_project.project.id
  principal  = data.betterado_group.tf-project-readers.id
  path       = "Iteration 1"
  permissions = {
		%s
  }
}
`, datahelper.JoinMap(permissions["iteration"], "=", "\n"))
	}

	return fmt.Sprintf(`
%s

data "betterado_group" "tf-project-readers" {
  project_id = betterado_project.project.id
  name       = "Readers"
}

resource "betterado_iteration_permissions" "root-permissions" {
  project_id = betterado_project.project.id
  principal  = data.betterado_group.tf-project-readers.id
  permissions = {
		%s
  }
}
%s
`, testutils.HclProjectResource(projectName), rootPermissions, iterationNode)
}
