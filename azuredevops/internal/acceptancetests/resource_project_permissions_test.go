//go:build (all || resource_project_permissions) && !exclude_resource_project_permissions

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const projectPermissionsAccNode = "betterado_project_permissions.test"

// TestAccProjectPermissions_SetPermissions sets permissions with mixed-case values
// on a group of its own, checks the read-back (the configured spelling is kept,
// the computed attributes are filled), the idempotent re-plan, an update, import
// and the destroy.
func TestAccProjectPermissions_SetPermissions(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tf := projectPermissionsAccNode

	initial := hclProjectPermissionsAcc(groupName, "", `    DELETE              = "Deny"
    EDIT_BUILD_STATUS   = "NotSet"
    WORK_ITEM_MOVE      = "Allow"
    DELETE_TEST_RESULTS = "Deny"`)
	updated := hclProjectPermissionsAcc(groupName, "", `    DELETE              = "Allow"
    WORK_ITEM_MOVE      = "Deny"
    DELETE_TEST_RESULTS = "allow"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             projectPermissionsAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: initial,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "project_id"),
					resource.TestCheckResourceAttrSet(tf, "principal"),
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttr(tf, "replace", "true"),
					resource.TestCheckResourceAttr(tf, "permissions.%", "4"),
					// The configured spelling is kept: no perpetual diff on case.
					resource.TestCheckResourceAttr(tf, "permissions.DELETE", "Deny"),
					resource.TestCheckResourceAttr(tf, "permissions.EDIT_BUILD_STATUS", "NotSet"),
					resource.TestCheckResourceAttr(tf, "permissions.WORK_ITEM_MOVE", "Allow"),
					resource.TestCheckResourceAttr(tf, "permissions.DELETE_TEST_RESULTS", "Deny"),
					// Computed read-back of the ACL.
					resource.TestCheckResourceAttrSet(tf, "inherit_permissions"),
					resource.TestCheckResourceAttr(tf, "effective_permissions.%", "25"),
					resource.TestCheckResourceAttr(tf, "effective_permissions.WORK_ITEM_MOVE", "allow"),
					resource.TestCheckResourceAttr(tf, "effective_permissions.DELETE", "deny"),
					resource.TestCheckResourceAttr(tf, "inherited_permissions.%", "25"),
					// And what the service holds.
					projectPermissionsAccCheckLive(tf, map[string]string{
						"DELETE": "deny", "EDIT_BUILD_STATUS": "notset", "WORK_ITEM_MOVE": "allow", "DELETE_TEST_RESULTS": "deny",
					}),
					projectPermissionsAccCaptureEvidence(tf),
				),
			},
			{
				// Idempotency: no diff, whatever the case of the values.
				Config:             initial,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "permissions.%", "3"),
					resource.TestCheckResourceAttr(tf, "permissions.DELETE", "Allow"),
					resource.TestCheckResourceAttr(tf, "permissions.WORK_ITEM_MOVE", "Deny"),
					resource.TestCheckResourceAttr(tf, "permissions.DELETE_TEST_RESULTS", "allow"),
					resource.TestCheckResourceAttr(tf, "effective_permissions.WORK_ITEM_MOVE", "deny"),
					projectPermissionsAccCheckLive(tf, map[string]string{
						"DELETE": "allow", "WORK_ITEM_MOVE": "deny", "DELETE_TEST_RESULTS": "allow", "EDIT_BUILD_STATUS": "notset",
					}),
				),
			},
			{
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccProjectPermissions_Import adopts an existing entry by "<token>/<principal>".
// The imported permissions are every bit the entry sets, so the created resource
// names only allow and deny values and sets replace, which leaves no other bit.
func TestAccProjectPermissions_Import(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tf := projectPermissionsAccNode
	config := hclProjectPermissionsAcc(groupName, "", `    WORK_ITEM_MOVE      = "allow"
    DELETE_TEST_RESULTS = "deny"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             projectPermissionsAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "permissions.WORK_ITEM_MOVE", "allow"),
					resource.TestCheckResourceAttr(tf, "permissions.DELETE_TEST_RESULTS", "deny"),
					projectPermissionsAccCheckLiveSetBits(tf, 2),
				),
			},
			{
				ResourceName:      tf,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// The id after an import is the canonical token: a plain plan of the same configuration is empty.
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccProjectPermissions_Replace flips replace between steps. With replace
// = false only the named permissions change and the others stay; with replace =
// true the entry ends up holding exactly the named permissions.
func TestAccProjectPermissions_Replace(t *testing.T) {
	groupName := testutils.GenerateResourceName()
	tf := projectPermissionsAccNode

	both := hclProjectPermissionsAcc(groupName, "true", `    WORK_ITEM_MOVE      = "allow"
    DELETE_TEST_RESULTS = "deny"`)
	mergeOne := hclProjectPermissionsAcc(groupName, "false", `    WORK_ITEM_MOVE = "deny"`)
	replaceOne := hclProjectPermissionsAcc(groupName, "true", `    WORK_ITEM_MOVE = "allow"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             projectPermissionsAccCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: both,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "replace", "true"),
					projectPermissionsAccCheckLiveSetBits(tf, 2),
				),
			},
			{
				// Merge: DELETE_TEST_RESULTS is not named any more and stays denied.
				Config: mergeOne,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "replace", "false"),
					resource.TestCheckResourceAttr(tf, "permissions.WORK_ITEM_MOVE", "deny"),
					projectPermissionsAccCheckLive(tf, map[string]string{"WORK_ITEM_MOVE": "deny", "DELETE_TEST_RESULTS": "deny"}),
					projectPermissionsAccCheckLiveSetBits(tf, 2),
				),
			},
			{
				Config:             mergeOne,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Replace: the unnamed DELETE_TEST_RESULTS is cleared.
				Config: replaceOne,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "replace", "true"),
					resource.TestCheckResourceAttr(tf, "permissions.WORK_ITEM_MOVE", "allow"),
					projectPermissionsAccCheckLive(tf, map[string]string{"WORK_ITEM_MOVE": "allow", "DELETE_TEST_RESULTS": "notset"}),
					projectPermissionsAccCheckLiveSetBits(tf, 1),
				),
			},
			{
				Config:             replaceOne,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccProjectPermissions_InvalidValue rejects a value that is not allow, deny or notset at plan time.
func TestAccProjectPermissions_InvalidValue(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclProjectPermissionsAcc(testutils.GenerateResourceName(), "", `    WORK_ITEM_MOVE = "maybe"`),
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
		},
	})
}
