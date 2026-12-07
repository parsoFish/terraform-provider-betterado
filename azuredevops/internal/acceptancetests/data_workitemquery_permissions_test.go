//go:build (all || data_workitemquery_permissions) && !exclude_data_workitemquery_permissions

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The data source reads the entry the resource wrote: the permissions set on the folder
// (every permission of the namespace), the inherited ones and the effective result.
func TestAccWorkItemQueryPermissionsDataSource_Read(t *testing.T) {
	probe := &wiqPermsProbe{}
	config := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: testutils.GenerateResourceName(), Folder: testutils.GenerateResourceName(), Scope: wiqPermsScopeFolder,
		Perms:      map[string]string{"Read": "allow", "Contribute": "deny"},
		DataSource: true,
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             probe.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(wiqPermsAccData, "id", wiqPermsAccPerms, "id"),
					resource.TestCheckResourceAttrPair(wiqPermsAccData, "project_id", wiqPermsAccPerms, "project_id"),
					resource.TestCheckResourceAttrPair(wiqPermsAccData, "path", wiqPermsAccPerms, "path"),
					resource.TestCheckResourceAttrPair(wiqPermsAccData, "principal", wiqPermsAccPerms, "principal"),
					// every permission of the namespace, not only the managed ones
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.%", "6"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Read", "allow"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Contribute", "deny"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "permissions.Delete", "notset"),
					resource.TestCheckResourceAttrPair(wiqPermsAccData, "inherit_permissions", wiqPermsAccPerms, "inherit_permissions"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "effective_permissions.Read", "allow"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "effective_permissions.Contribute", "deny"),
					resource.TestCheckResourceAttr(wiqPermsAccData, "inherited_permissions.%", "6"),
					probe.capture(wiqPermsAccPerms),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// A folder that does not exist cannot be read.
func TestAccWorkItemQueryPermissionsDataSource_UnknownFolder(t *testing.T) {
	config := wiqPermsAccConfig(wiqPermsAccOptions{
		Group: testutils.GenerateResourceName(), Scope: wiqPermsScopeShared,
		DataSource: true,
	})
	config = regexp.MustCompile(`"/"`).ReplaceAllString(config, `"/invalid"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config, ExpectError: regexp.MustCompile("Unable to find query")},
		},
	})
}
