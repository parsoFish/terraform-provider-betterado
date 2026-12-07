//go:build (all || resource_workitemquery_permissions) && !exclude_resource_workitemquery_permissions

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The permissions are written with mixed letter case on purpose: the service answers in
// lower case, and the resource keeps the case of the configuration, so there is no diff.

func TestAccWorkItemQueryPermissions_SetProjectPermissions(t *testing.T) {
	probe := &wiqPermsProbe{}
	config := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: testutils.GenerateResourceName(),
		Scope: wiqPermsScopeProject,
		Perms: map[string]string{"Contribute": "Allow", "Delete": "Deny", "ManagePermissions": "NotSet"},
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             probe.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(wiqPermsAccPerms, "project_id"),
					resource.TestCheckResourceAttrSet(wiqPermsAccPerms, "principal"),
					resource.TestCheckNoResourceAttr(wiqPermsAccPerms, "path"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.%", "3"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Contribute", "Allow"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Delete", "Deny"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.ManagePermissions", "NotSet"),
					probe.capture(wiqPermsAccPerms),
				),
			},
			// Idempotency: the service's lower case answer must not show as a diff.
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccWorkItemQueryPermissions_UpdateProjectPermissions(t *testing.T) {
	probe := &wiqPermsProbe{}
	group := testutils.GenerateResourceName()
	config1 := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: group, Scope: wiqPermsScopeProject,
		Perms: map[string]string{"Contribute": "Allow", "Delete": "Deny", "ManagePermissions": "NotSet"},
	})
	config2 := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: group, Scope: wiqPermsScopeProject,
		Perms: map[string]string{"Contribute": "Deny", "Delete": "Allow", "ManagePermissions": "Deny"},
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             probe.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(wiqPermsAccPerms, "project_id"),
					resource.TestCheckResourceAttrSet(wiqPermsAccPerms, "principal"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.%", "3"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Contribute", "Allow"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Delete", "Deny"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.ManagePermissions", "NotSet"),
					probe.capture(wiqPermsAccPerms),
				),
			},
			{Config: config1, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.%", "3"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Contribute", "Deny"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Delete", "Allow"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.ManagePermissions", "Deny"),
					probe.capture(wiqPermsAccPerms),
				),
			},
			{Config: config2, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccWorkItemQueryPermissions_SetSharedQueriesPermissions(t *testing.T) {
	probe := &wiqPermsProbe{}
	config := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: testutils.GenerateResourceName(),
		Scope: wiqPermsScopeShared,
		Perms: map[string]string{"Contribute": "Allow", "Delete": "Deny", "ManagePermissions": "NotSet"},
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             probe.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(wiqPermsAccPerms, "project_id"),
					resource.TestCheckResourceAttrSet(wiqPermsAccPerms, "principal"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "path", "/"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.%", "3"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Contribute", "Allow"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Delete", "Deny"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.ManagePermissions", "NotSet"),
					probe.capture(wiqPermsAccPerms),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccWorkItemQueryPermissions_SetInvalidFolderPermissions(t *testing.T) {
	config := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: testutils.GenerateResourceName(),
		Scope: wiqPermsScopeShared,
		Perms: map[string]string{"Contribute": "Allow", "Delete": "Deny", "ManagePermissions": "NotSet"},
	})
	// The same configuration with a folder that does not exist.
	config = regexp.MustCompile(`"/"`).ReplaceAllString(config, `"/invalid"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to find query"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(wiqPermsAccPerms, "project_id"),
					resource.TestCheckNoResourceAttr(wiqPermsAccPerms, "principal"),
					resource.TestCheckNoResourceAttr(wiqPermsAccPerms, "permissions.Contribute"),
				),
			},
		},
	})
}

// A folder of its own: the computed ACL details, the update that drops a permission the
// configuration no longer names, and both import forms.
func TestAccWorkItemQueryPermissions_ImportAndComputed(t *testing.T) {
	probe := &wiqPermsProbe{}
	group, folder := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	config1 := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: group, Folder: folder, Scope: wiqPermsScopeFolder,
		Perms: map[string]string{"Read": "allow", "Contribute": "deny"},
	})
	config2 := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: group, Folder: folder, Scope: wiqPermsScopeFolder,
		Perms: map[string]string{"Read": "allow", "Delete": "allow"},
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             probe.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "path", folder),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "replace", "true"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.%", "2"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Read", "allow"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Contribute", "deny"),
					// computed from the service's extended ACL information
					resource.TestCheckResourceAttrSet(wiqPermsAccPerms, "inherit_permissions"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "effective_permissions.Read", "allow"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "effective_permissions.Contribute", "deny"),
					resource.TestCheckResourceAttrSet(wiqPermsAccPerms, "effective_permissions.Delete"),
					resource.TestCheckResourceAttrSet(wiqPermsAccPerms, "inherited_permissions.Read"),
					probe.capture(wiqPermsAccPerms),
				),
			},
			{Config: config1, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.%", "2"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Delete", "allow"),
					resource.TestCheckNoResourceAttr(wiqPermsAccPerms, "permissions.Contribute"),
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "effective_permissions.Delete", "allow"),
					probe.capture(wiqPermsAccPerms),
				),
			},
			{Config: config2, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config:            config2,
				ResourceName:      wiqPermsAccPerms,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:            config2,
				ResourceName:      wiqPermsAccPerms,
				ImportState:       true,
				ImportStateIdFunc: wiqPermsAccFriendlyImportID(wiqPermsAccPerms),
				ImportStateVerify: true,
			},
		},
	})
}

// wiqPermsAccFriendlyImportID builds "<project id>/<path>/<principal>" from the state.
func wiqPermsAccFriendlyImportID(tfNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", tfNode)
		}
		attrs := res.Primary.Attributes
		return attrs["project_id"] + "/" + attrs["path"] + "/" + attrs["principal"], nil
	}
}

// replace = false merges into the entry, replace = true clears what the configuration
// does not name. The data source shows the whole entry.
func TestAccWorkItemQueryPermissions_Replace(t *testing.T) {
	probe := &wiqPermsProbe{}
	group, folder := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	options := func(replace string, perms map[string]string) string {
		return wiqPermsAccConfig(wiqPermsAccOptions{
			Group: group, Folder: folder, Scope: wiqPermsScopeFolder, Replace: replace, Perms: perms, DataSource: true,
		})
	}
	merge1 := options("false", map[string]string{"Contribute": "allow", "Delete": "allow"})
	merge2 := options("false", map[string]string{"Read": "allow"})
	replaced := options("true", map[string]string{"Read": "allow"})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             probe.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: merge1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "replace", "false"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Contribute", "allow"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Delete", "allow"),
					probe.capture(wiqPermsAccPerms),
				),
			},
			{
				// merge: the permissions written earlier and not named now are kept
				Config: merge2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.%", "1"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Read", "allow"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Contribute", "allow"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Delete", "allow"),
				),
			},
			{Config: merge2, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				// replace: everything the configuration does not name is cleared
				Config: replaced,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "replace", "true"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Read", "allow"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Contribute", "notset"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Delete", "notset"),
				),
			},
			{Config: replaced, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// A permission value the service does not know is rejected at plan time, whatever its case.
func TestAccWorkItemQueryPermissions_RejectsUnknownPermissionValue(t *testing.T) {
	config := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: testutils.GenerateResourceName(),
		Scope: wiqPermsScopeProject,
		Perms: map[string]string{"Read": "permit"},
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config, PlanOnly: true, ExpectError: regexp.MustCompile(`(?s)must be one of.*allow.*deny.*notset`)},
		},
	})
}

// The folder the permissions are set on is deleted: the resource leaves the state on the
// next refresh instead of failing it.
func TestAccWorkItemQueryPermissions_ParentDeletedOutsideTerraform(t *testing.T) {
	probe := &wiqPermsProbe{}
	group, folder := testutils.GenerateResourceName(), testutils.GenerateResourceName()
	options := func(deleted bool) string {
		return wiqPermsAccConfig(wiqPermsAccOptions{
			Group: group, Folder: folder, Scope: wiqPermsScopeFolder, FolderDeleted: deleted,
			Perms: map[string]string{"Read": "allow", "Contribute": "deny"},
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             probe.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: options(false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(wiqPermsAccPerms, "permissions.Read", "allow"),
					probe.capture(wiqPermsAccPerms),
				),
			},
			{
				// The folder goes to the recycle bin. The refresh that follows the apply finds the
				// permissions' folder gone, so the plan wants to create them again.
				Config:             options(true),
				ExpectNonEmptyPlan: true,
				Check:              resource.TestCheckResourceAttr(wiqPermsAccFolder, "is_deleted", "true"),
			},
			{
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
				Check: func(s *terraform.State) error {
					if _, found := s.RootModule().Resources[wiqPermsAccPerms]; found {
						return fmt.Errorf("%s is still in state although its folder was deleted", wiqPermsAccPerms)
					}
					return nil
				},
			},
		},
	})
}
