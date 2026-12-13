//go:build (all || resource_tagging_permissions) && !exclude_resource_tagging_permissions

package acceptancetests

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const taggingPermissionsNode = "betterado_tagging_permissions.test"

// The tests share the project's tagging token but each uses a group of its own, and run
// one at a time (resource.Test): a group is a principal nothing else has ever set.

// A value written as Allow, Deny or NotSet is kept as written and does not diff against
// the lower case the service holds (security-permissions-100, security-permissions-251).
func TestAccTaggingPermissions_SetPermissions(t *testing.T) {
	testutils.LockSharedObjects(t)
	groupName := testutils.GenerateResourceName()
	config := taggingPermissionsHCL(groupName, map[string]string{
		"Enumerate": "Deny",
		"Create":    "NotSet",
		"Update":    "Deny",
		"Delete":    "Deny",
	}, "")
	var who taggingPermissionsIdentity

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             who.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(taggingPermissionsNode, "project_id"),
					resource.TestCheckResourceAttrSet(taggingPermissionsNode, "principal"),
					resource.TestCheckNoResourceAttr(taggingPermissionsNode, "path"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "replace", "true"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Enumerate", "Deny"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Create", "NotSet"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Update", "Deny"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Delete", "Deny"),
					who.remember(taggingPermissionsNode),
					checkTaggingPermissionsLive(taggingPermissionsNode, map[string]string{
						"Enumerate": "deny", "Create": "notset", "Update": "deny", "Delete": "deny",
					}, true),
				),
			},
			// Idempotency: the mixed case must not diff.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccTaggingPermissions_UpdatePermissions(t *testing.T) {
	testutils.LockSharedObjects(t)
	groupName := testutils.GenerateResourceName()
	config1 := taggingPermissionsHCL(groupName, map[string]string{
		"Enumerate": "Allow",
		"Create":    "NotSet",
		"Update":    "Deny",
		"Delete":    "Deny",
	}, "")
	config2 := taggingPermissionsHCL(groupName, map[string]string{
		"Enumerate": "Deny",
		"Create":    "Deny",
		"Update":    "NotSet",
		"Delete":    "Allow",
	}, "")
	var who taggingPermissionsIdentity

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             who.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(taggingPermissionsNode, "project_id"),
					resource.TestCheckResourceAttrSet(taggingPermissionsNode, "principal"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Enumerate", "Allow"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Create", "NotSet"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Update", "Deny"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Delete", "Deny"),
					who.remember(taggingPermissionsNode),
					checkTaggingPermissionsLive(taggingPermissionsNode, map[string]string{
						"Enumerate": "allow", "Create": "notset", "Update": "deny", "Delete": "deny",
					}, true),
				),
			},
			{
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Enumerate", "Deny"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Create", "Deny"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Update", "NotSet"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.Delete", "Allow"),
					checkTaggingPermissionsLive(taggingPermissionsNode, map[string]string{
						"Enumerate": "deny", "Create": "deny", "Update": "notset", "Delete": "allow",
					}, true),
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

// The computed attributes, import, and the in-place update of an imported resource
// (security-permissions-096, -097, -098, -099, -234).
func TestAccTaggingPermissions_computedAndImport(t *testing.T) {
	testutils.LockSharedObjects(t)
	groupName := testutils.GenerateResourceName()
	config := taggingPermissionsHCL(groupName, map[string]string{
		"Enumerate": "allow",
		"Update":    "deny",
	}, "")
	var who taggingPermissionsIdentity

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             who.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(taggingPermissionsNode, "id"),
					resource.TestCheckResourceAttrSet(taggingPermissionsNode, "inherit_permissions"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "effective_permissions.%", "4"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "effective_permissions.Enumerate", "allow"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "effective_permissions.Update", "deny"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "inherited_permissions.%", "4"),
					who.remember(taggingPermissionsNode),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            taggingPermissionsNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeouts"},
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

// replace = false merges and keeps what the configuration does not name; replace = true
// clears it. Both are asserted against the service (security-permissions-102, -264).
func TestAccTaggingPermissions_replace(t *testing.T) {
	testutils.LockSharedObjects(t)
	groupName := testutils.GenerateResourceName()
	initial := taggingPermissionsHCL(groupName, map[string]string{
		"Enumerate": "allow",
		"Create":    "allow",
	}, "")
	merge := taggingPermissionsHCL(groupName, map[string]string{
		"Update": "allow",
	}, "replace = false")
	replace := taggingPermissionsHCL(groupName, map[string]string{
		"Update": "allow",
	}, "replace = true")
	mergeAgain := taggingPermissionsHCL(groupName, map[string]string{
		"Delete": "deny",
	}, "replace = false")
	var who taggingPermissionsIdentity

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             who.checkDestroyed,
		Steps: []resource.TestStep{
			{
				Config: initial,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(taggingPermissionsNode, "replace", "true"),
					who.remember(taggingPermissionsNode),
					checkTaggingPermissionsLive(taggingPermissionsNode, map[string]string{"Enumerate": "allow", "Create": "allow"}, true),
				),
			},
			// merge: the permissions written before survive.
			{
				Config: merge,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(taggingPermissionsNode, "replace", "false"),
					resource.TestCheckResourceAttr(taggingPermissionsNode, "permissions.%", "1"),
					checkTaggingPermissionsLive(taggingPermissionsNode, map[string]string{"Enumerate": "allow", "Create": "allow", "Update": "allow"}, true),
				),
			},
			{
				Config:             merge,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// flipped to replace: what the configuration does not name is cleared.
			{
				Config: replace,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(taggingPermissionsNode, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(taggingPermissionsNode, "replace", "true"),
					checkTaggingPermissionsLive(taggingPermissionsNode, map[string]string{"Update": "allow"}, true),
				),
			},
			{
				Config:             replace,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// merge again: Update survives, Delete is added.
			{
				Config: mergeAgain,
				Check: resource.ComposeTestCheckFunc(
					checkTaggingPermissionsLive(taggingPermissionsNode, map[string]string{"Update": "allow", "Delete": "deny"}, true),
				),
			},
			// back to replace with Update named: Delete is cleared, and the permission left
			// is one the configuration manages, so the destroy that follows removes it.
			{
				Config: replace,
				Check: resource.ComposeTestCheckFunc(
					checkTaggingPermissionsLive(taggingPermissionsNode, map[string]string{"Update": "allow"}, true),
				),
			},
		},
	})
}

// A value that is not allow, deny or notset is refused at plan time (security-permissions-100).
func TestAccTaggingPermissions_rejectsAnInvalidValue(t *testing.T) {
	testutils.LockSharedObjects(t)
	groupName := testutils.GenerateResourceName()

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      taggingPermissionsHCL(groupName, map[string]string{"Enumerate": "maybe"}, ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)allow.*deny.*notset`),
			},
		},
	})
}
