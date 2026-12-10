//go:build (all || resource_area_permissions) && !exclude_resource_area_permissions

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
	areaPermissionsAccNode     = "betterado_area_permissions.test"
	areaPermissionsAccRootNode = "betterado_area_permissions.root-permissions"
	areaPermissionsAccDataNode = "data.betterado_area_permissions.test"
	areaPermissionsAccTrimPath = `trimprefix(betterado_area.test.full_path, "/")`
)

func areaPermissionsAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// areaPermissionsAccTokenAndPrincipal splits the resource ID "<acl token>/<principal>".
func areaPermissionsAccTokenAndPrincipal(attrs map[string]string) (token, principal string, err error) {
	id := attrs["id"]
	i := strings.LastIndex(id, "/")
	if i <= 0 {
		return "", "", fmt.Errorf("id %q is not <acl token>/<principal>", id)
	}
	return id[:i], id[i+1:], nil
}

// areaPermissionsAccDetails reads the ACE the API holds for the principal on the
// token behind a resource in state.
func areaPermissionsAccDetails(attrs map[string]string) (*securityhelper.PrincipalACEDetails, string, error) {
	token, principal, err := areaPermissionsAccTokenAndPrincipal(attrs)
	if err != nil {
		return nil, "", err
	}
	clients, err := areaPermissionsAccClient()
	if err != nil {
		return nil, "", fmt.Errorf("building ADO client: %w", err)
	}
	sn, err := securityhelper.NewSecurityNamespace(context.Background(), clients, securityhelper.SecurityNamespaceIDValues.CSS,
		func(_ *client.AggregatedClient) (string, error) { return token, nil })
	if err != nil {
		return nil, "", err
	}
	details, err := sn.GetPrincipalACEDetails(principal)
	return details, token, err
}

// checkAreaPermissionsLive asserts the ACE the API holds for the principal shows
// each action as allow, deny or notset, and records the raw ACL once as evidence.
func checkAreaPermissionsLive(tfNode string, want map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		// The service is eventually consistent: a read right after a write can still
		// serve the previous ACE, so the assertion retries until it holds.
		var token string
		err := testutils.EventuallyGone(func() error {
			details, tok, err := areaPermissionsAccDetails(res.Primary.Attributes)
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
		clients, err := areaPermissionsAccClient()
		if err != nil {
			return err
		}
		nsID := securityhelper.SecurityNamespaceIDValues.CSS
		nsUUID := uuid.UUID(nsID)
		acl, err := clients.SecurityClient.QueryAccessControlLists(context.Background(), security.QueryAccessControlListsArgs{
			SecurityNamespaceId: &nsUUID,
			Token:               &token,
			IncludeExtendedInfo: converter.Bool(true),
		})
		if err == nil {
			url := fmt.Sprintf("%s/_apis/accesscontrollists/%s?token=%s&includeExtendedInfo=true&api-version=7.1",
				strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), nsUUID, token)
			_ = testutils.CaptureLiveEvidence("acceptance-resource-area-permissions", url, acl)
		}
		return nil
	}
}

// checkAreaPermissionsDestroyed asserts no betterado_area_permissions in state still
// has an ACE with permissions set for its principal on its token.
func checkAreaPermissionsDestroyed(s *terraform.State) error {
	clients, err := areaPermissionsAccClient()
	if err != nil {
		return fmt.Errorf("building ADO client: %w", err)
	}
	nsUUID := uuid.UUID(securityhelper.SecurityNamespaceIDValues.CSS)
	for address, res := range s.RootModule().Resources {
		if res.Type != "betterado_area_permissions" || strings.HasPrefix(address, "data.") {
			continue
		}
		token, principal, err := areaPermissionsAccTokenAndPrincipal(res.Primary.Attributes)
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

// areaPermissionsAccDeleteAreaByName deletes a root-level area of the shared fixture
// project straight through the API, the way an administrator would outside Terraform.
// It only ever deletes the area whose generated name the test passes in.
func areaPermissionsAccDeleteAreaByName(t *testing.T, areaName string) {
	t.Helper()
	clients, err := areaPermissionsAccClient()
	if err != nil {
		t.Fatalf("building ADO client: %v", err)
	}
	projectName := SharedFixtureProjectName
	project, err := clients.CoreClient.GetProject(context.Background(), core.GetProjectArgs{ProjectId: &projectName})
	if err != nil || project == nil || project.Id == nil {
		t.Fatalf("reading the shared project: %v", err)
	}
	projectID := project.Id.String()
	structure := workitemtracking.TreeStructureGroupValues.Areas
	depth := 0
	root, err := clients.WorkItemTrackingClient.GetClassificationNode(context.Background(), workitemtracking.GetClassificationNodeArgs{
		Project: &projectID, StructureGroup: &structure, Depth: &depth,
	})
	if err != nil {
		t.Fatalf("reading the root area: %v", err)
	}
	if err := clients.WorkItemTrackingClient.DeleteClassificationNode(context.Background(), workitemtracking.DeleteClassificationNodeArgs{
		Project: &projectID, StructureGroup: &structure, Path: &areaName, ReclassifyId: root.Id,
	}); err != nil {
		t.Fatalf("deleting area %q outside Terraform: %v", areaName, err)
	}
}

func areaPermissionsAccImportID(tfNode string) resource.ImportStateIdFunc {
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

// hclAreaPermissionsShared is an area node in the shared fixture project and the
// project's Readers group, which the tests set permissions for on that node.
func hclAreaPermissionsShared(areaName string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %q
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.shared.id
  name       = "Readers"
}

resource "betterado_area" "test" {
  project_id = data.betterado_project.shared.id
  name       = %q
}
`, SharedFixtureProjectName, areaName)
}

// hclAreaPermissionsOnNode manages permissions of Readers on the test area node.
func hclAreaPermissionsOnNode(areaName, extraArgs string, permissions ...string) string {
	return hclAreaPermissionsShared(areaName) + fmt.Sprintf(`
resource "betterado_area_permissions" "test" {
  project_id = data.betterado_project.shared.id
  path       = %s
  principal  = data.betterado_group.readers.descriptor
  %s
  permissions = {
    %s
  }
}
`, areaPermissionsAccTrimPath, extraArgs, strings.Join(permissions, "\n    "))
}

func TestAccAreaPermissions_SetPermissions(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	config := hclAreaPermissions(projectName, map[string]map[string]string{
		"root": {
			"CREATE_CHILDREN": "Deny",
			"GENERIC_READ":    "NotSet",
			"DELETE":          "Deny",
			"WORK_ITEM_WRITE": "Deny",
		},
	})
	tfNodeRoot := areaPermissionsAccRootNode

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
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.WORK_ITEM_WRITE", "Deny"),
					// what the service reports back
					resource.TestCheckResourceAttrSet(tfNodeRoot, "inherit_permissions"),
					resource.TestCheckResourceAttr(tfNodeRoot, "effective_permissions.DELETE", "deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "effective_permissions.CREATE_CHILDREN", "deny"),
					resource.TestCheckResourceAttrSet(tfNodeRoot, "inherited_permissions.%"),
					checkAreaPermissionsLive(tfNodeRoot, map[string]string{
						"CREATE_CHILDREN": "deny", "GENERIC_READ": "notset", "DELETE": "deny", "WORK_ITEM_WRITE": "deny",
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
				ImportStateIdFunc: areaPermissionsAccImportID(tfNodeRoot),
				// the configured letter case and the not set entries are not recoverable from the service
				ImportStateVerifyIgnore: []string{"permissions"},
			},
		},
	})
}

func TestAccAreaPermissions_UpdatePermissions(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	config1 := hclAreaPermissions(projectName, map[string]map[string]string{
		"root": {
			"CREATE_CHILDREN": "Deny",
			"GENERIC_READ":    "NotSet",
			"DELETE":          "Deny",
			"WORK_ITEM_WRITE": "Deny",
		},
	})
	config2 := hclAreaPermissions(projectName, map[string]map[string]string{
		"root": {
			"CREATE_CHILDREN": "Deny",
			"GENERIC_READ":    "Allow",
			"DELETE":          "Deny",
			"WORK_ITEM_WRITE": "Deny",
		},
	})
	tfNodeRoot := areaPermissionsAccRootNode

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
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.WORK_ITEM_WRITE", "Deny"),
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
					resource.TestCheckResourceAttr(tfNodeRoot, "permissions.WORK_ITEM_WRITE", "Deny"),
					resource.TestCheckResourceAttr(tfNodeRoot, "effective_permissions.GENERIC_READ", "allow"),
					checkAreaPermissionsLive(tfNodeRoot, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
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

// TestAccAreaPermissions_childArea sets permissions on an area under the shared
// project's root: read-back of the ACL details, idempotency, an update, an import
// and the destroy check against the API.
func TestAccAreaPermissions_childArea(t *testing.T) {
	areaName := testutils.GenerateResourceName()
	config1 := hclAreaPermissionsOnNode(areaName, "", `GENERIC_READ = "Allow"`, `DELETE = "DENY"`)
	config2 := hclAreaPermissionsOnNode(areaName, "", `GENERIC_READ = "deny"`, `GENERIC_WRITE = "allow"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAreaPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(areaPermissionsAccNode, "project_id", "data.betterado_project.shared", "id"),
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "path", areaName),
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "replace", "true"),
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "permissions.GENERIC_READ", "Allow"),
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "permissions.DELETE", "DENY"),
					resource.TestCheckResourceAttrSet(areaPermissionsAccNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "effective_permissions.GENERIC_READ", "allow"),
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "effective_permissions.DELETE", "deny"),
					resource.TestCheckResourceAttrSet(areaPermissionsAccNode, "inherited_permissions.GENERIC_READ"),
					checkAreaPermissionsLive(areaPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny", "GENERIC_WRITE": "notset"}),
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
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "permissions.GENERIC_READ", "deny"),
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "permissions.GENERIC_WRITE", "allow"),
					resource.TestCheckNoResourceAttr(areaPermissionsAccNode, "permissions.DELETE"),
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "effective_permissions.GENERIC_WRITE", "allow"),
					// replace is on: the DELETE the configuration no longer names is cleared
					checkAreaPermissionsLive(areaPermissionsAccNode, map[string]string{"GENERIC_READ": "deny", "GENERIC_WRITE": "allow", "DELETE": "notset"}),
				),
			},
			{
				ResourceName:      areaPermissionsAccNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: areaPermissionsAccImportID(areaPermissionsAccNode),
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

// TestAccAreaPermissions_replaceFlag proves the merge path keeps permissions the
// configuration does not name and that flipping replace on clears them.
func TestAccAreaPermissions_replaceFlag(t *testing.T) {
	areaName := testutils.GenerateResourceName()
	both := hclAreaPermissionsOnNode(areaName, "", `GENERIC_READ = "allow"`, `DELETE = "deny"`)
	merge := hclAreaPermissionsOnNode(areaName, "replace = false", `GENERIC_READ = "allow"`)
	mergeAdd := hclAreaPermissionsOnNode(areaName, "replace = false", `GENERIC_READ = "allow"`, `GENERIC_WRITE = "deny"`)
	replace := hclAreaPermissionsOnNode(areaName, "replace = true", `GENERIC_READ = "allow"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAreaPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: both,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "replace", "true"),
					checkAreaPermissionsLive(areaPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
				),
			},
			{
				// merge: DELETE is no longer named but stays denied
				Config: merge,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "replace", "false"),
					checkAreaPermissionsLive(areaPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
				),
			},
			{
				Config: mergeAdd,
				Check: checkAreaPermissionsLive(areaPermissionsAccNode,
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
					resource.TestCheckResourceAttr(areaPermissionsAccNode, "replace", "true"),
					checkAreaPermissionsLive(areaPermissionsAccNode,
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

// TestAccAreaPermissions_areaDeletedOutsideTerraform: the area is deleted behind
// Terraform's back. Refresh must drop the permissions from state instead of
// failing, and the configuration must apply again afterwards.
func TestAccAreaPermissions_areaDeletedOutsideTerraform(t *testing.T) {
	areaName := testutils.GenerateResourceName()
	config := hclAreaPermissionsOnNode(areaName, "", `GENERIC_READ = "allow"`, `DELETE = "deny"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAreaPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  checkAreaPermissionsLive(areaPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
			},
			{
				PreConfig:          func() { areaPermissionsAccDeleteAreaByName(t, areaName) },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  checkAreaPermissionsLive(areaPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
			},
		},
	})
}

func TestAccAreaPermissions_invalidPermissionValue(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
resource "betterado_area_permissions" "test" {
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

func TestAccAreaPermissionsDataSource_basic(t *testing.T) {
	areaName := testutils.GenerateResourceName()
	resourceOnly := hclAreaPermissionsOnNode(areaName, "", `GENERIC_READ = "allow"`, `DELETE = "deny"`)
	config := resourceOnly + `
data "betterado_area_permissions" "test" {
  project_id = data.betterado_project.shared.id
  path       = betterado_area_permissions.test.path
  principal  = data.betterado_group.readers.descriptor
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkAreaPermissionsDestroyed,
		Steps: []resource.TestStep{
			// The permissions are written first: the data source is added in a later step,
			// because the service can serve the previous ACE for a moment after a write.
			{
				Config: resourceOnly,
				Check:  checkAreaPermissionsLive(areaPermissionsAccNode, map[string]string{"GENERIC_READ": "allow", "DELETE": "deny"}),
			},
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(areaPermissionsAccDataNode, "id", areaPermissionsAccNode, "id"),
					resource.TestCheckResourceAttr(areaPermissionsAccDataNode, "path", areaName),
					resource.TestCheckResourceAttr(areaPermissionsAccDataNode, "permissions.GENERIC_READ", "allow"),
					resource.TestCheckResourceAttr(areaPermissionsAccDataNode, "permissions.DELETE", "deny"),
					resource.TestCheckResourceAttr(areaPermissionsAccDataNode, "permissions.GENERIC_WRITE", "notset"),
					resource.TestCheckResourceAttrSet(areaPermissionsAccDataNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(areaPermissionsAccDataNode, "effective_permissions.GENERIC_READ", "allow"),
					resource.TestCheckResourceAttr(areaPermissionsAccDataNode, "effective_permissions.DELETE", "deny"),
					resource.TestCheckResourceAttrSet(areaPermissionsAccDataNode, "inherited_permissions.GENERIC_READ"),
				),
			},
		},
	})
}

func hclAreaPermissions(projectName string, permissions map[string]map[string]string) string {
	rootPermissions := datahelper.JoinMap(permissions["root"], "=", "\n")

	return fmt.Sprintf(`
%s

data "betterado_group" "tf-project-readers" {
  project_id = betterado_project.project.id
  name       = "Readers"
}

resource "betterado_area_permissions" "root-permissions" {
  project_id = betterado_project.project.id
  principal  = data.betterado_group.tf-project-readers.id
  permissions = {
		%s
  }
}


`, testutils.HclProjectResource(projectName), rootPermissions)
}
