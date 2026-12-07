//go:build (all || resource_build_definition_permissions) && !exclude_resource_build_definition_permissions

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBuildDefinitionPermissions_SetPermissions sets four permissions in mixed
// letter case on a definition in the shared fixture project: the case the config
// uses is kept in state, the service holds the lower-case value, and the computed
// ACL attributes are filled.
func TestAccBuildDefinitionPermissions_SetPermissions(t *testing.T) {
	definitionName := testutils.GenerateResourceName()
	config := hclBuildDefinitionPermissionsConfig(definitionName, `\`, nil, map[string]string{
		"ViewBuilds":         "Allow",
		"EditBuildQuality":   "NotSet",
		"RetainIndefinitely": "Deny",
		"DeleteBuilds":       "Deny",
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsNode, "project_id"),
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsNode, "principal"),
					resource.TestCheckNoResourceAttr(buildDefinitionPermissionsNode, "path"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "replace", "true"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.ViewBuilds", "Allow"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.EditBuildQuality", "NotSet"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.RetainIndefinitely", "Deny"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.DeleteBuilds", "Deny"),
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsNode, "inherit_permissions"),
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsNode, "effective_permissions.%"),
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsNode, "inherited_permissions.%"),
					checkBuildDefinitionPermissionsLive(buildDefinitionPermissionsNode, true, map[string]string{
						"ViewBuilds":         "allow",
						"EditBuildQuality":   "notset",
						"RetainIndefinitely": "deny",
						"DeleteBuilds":       "deny",
					}),
				),
			},
			{
				// idempotency: the mixed case in config does not diff against the service
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccBuildDefinitionPermissions_UpdatePermissions changes a permission and
// moves the definition to a folder (its ACL token changes with the folder).
func TestAccBuildDefinitionPermissions_UpdatePermissions(t *testing.T) {
	definitionName := testutils.GenerateResourceName()
	config1 := hclBuildDefinitionPermissionsConfig(definitionName, `\`, nil, map[string]string{
		"ViewBuilds":         "Deny",
		"EditBuildQuality":   "NotSet",
		"RetainIndefinitely": "Deny",
		"DeleteBuilds":       "Deny",
	})
	config2 := hclBuildDefinitionPermissionsConfig(definitionName, `\dir1\dir2`, nil, map[string]string{
		"ViewBuilds":         "Deny",
		"EditBuildQuality":   "Allow",
		"RetainIndefinitely": "Deny",
		"DeleteBuilds":       "Deny",
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config1,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsNode, "project_id"),
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsNode, "principal"),
					resource.TestCheckNoResourceAttr(buildDefinitionPermissionsNode, "path"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.ViewBuilds", "Deny"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.EditBuildQuality", "NotSet"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.RetainIndefinitely", "Deny"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.DeleteBuilds", "Deny"),
				),
			},
			{
				Config: config2,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsNode, "project_id"),
					resource.TestCheckResourceAttrSet(buildDefinitionPermissionsNode, "principal"),
					resource.TestCheckNoResourceAttr(buildDefinitionPermissionsNode, "path"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.%", "4"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.ViewBuilds", "Deny"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.EditBuildQuality", "Allow"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.RetainIndefinitely", "Deny"),
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.DeleteBuilds", "Deny"),
					resource.TestCheckResourceAttrWith(buildDefinitionPermissionsNode, "id", func(v string) error {
						if !strings.Contains(v, "/dir1/dir2/") {
							return fmt.Errorf("id %q does not carry the new folder in its token", v)
						}
						return nil
					}),
					checkBuildDefinitionPermissionsLive(buildDefinitionPermissionsNode, false, map[string]string{
						"ViewBuilds":       "deny",
						"EditBuildQuality": "allow",
					}),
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

// TestAccBuildDefinitionPermissions_Import adopts an existing ACE by
// "<acl token>/<principal>": the import names every permission the ACE sets.
func TestAccBuildDefinitionPermissions_Import(t *testing.T) {
	definitionName := testutils.GenerateResourceName()
	config := hclBuildDefinitionPermissionsConfig(definitionName, `\dir1`, nil, map[string]string{
		"ViewBuilds":         "allow",
		"RetainIndefinitely": "deny",
		"DeleteBuilds":       "deny",
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "permissions.%", "3"),
					checkBuildDefinitionPermissionsLive(buildDefinitionPermissionsNode, true, map[string]string{
						"ViewBuilds":         "allow",
						"RetainIndefinitely": "deny",
						"DeleteBuilds":       "deny",
					}),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      buildDefinitionPermissionsNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccBuildDefinitionPermissions_Replace proves what `replace` does to
// permissions the config does not name: replace = true clears them, replace = false
// keeps them, and flipping between the two changes nothing else.
func TestAccBuildDefinitionPermissions_Replace(t *testing.T) {
	definitionName := testutils.GenerateResourceName()
	replaceTrue, replaceFalse := true, false
	step := func(replace *bool, perms map[string]string, live map[string]string) resource.TestStep {
		return resource.TestStep{
			Config: hclBuildDefinitionPermissionsConfig(definitionName, `\`, replace, perms),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "replace", strconv.FormatBool(*replace)),
				checkBuildDefinitionPermissionsLive(buildDefinitionPermissionsNode, false, live),
			),
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionPermissionsDestroyed,
		Steps: []resource.TestStep{
			// two permissions held
			step(&replaceTrue, map[string]string{"ViewBuilds": "allow", "DeleteBuilds": "deny"},
				map[string]string{"ViewBuilds": "allow", "DeleteBuilds": "deny"}),
			// replace = true: DeleteBuilds is no longer named, so it is cleared
			step(&replaceTrue, map[string]string{"ViewBuilds": "allow"},
				map[string]string{"ViewBuilds": "allow", "DeleteBuilds": "notset"}),
			// replace = false: only the named permission changes, ViewBuilds is kept
			step(&replaceFalse, map[string]string{"EditBuildQuality": "allow"},
				map[string]string{"ViewBuilds": "allow", "EditBuildQuality": "allow", "DeleteBuilds": "notset"}),
			{
				Config:             hclBuildDefinitionPermissionsConfig(definitionName, `\`, &replaceFalse, map[string]string{"EditBuildQuality": "allow"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// back to replace = true: the unmanaged ViewBuilds is cleared again
			step(&replaceTrue, map[string]string{"EditBuildQuality": "allow"},
				map[string]string{"ViewBuilds": "notset", "EditBuildQuality": "allow"}),
		},
	})
}

// TestAccBuildDefinitionPermissions_DefinitionDeletedOutOfBand deletes the build
// definition behind Terraform's back: the permissions resource must leave state on
// the next refresh instead of failing it. The definition is made through the API and
// not by Terraform, so the test measures this resource alone.
func TestAccBuildDefinitionPermissions_DefinitionDeletedOutOfBand(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	projectID, definitionID := createBuildDefinitionPermissionsExternalDefinition(t)
	config := hclBuildDefinitionPermissionsExternalConfig(definitionID, map[string]string{
		"ViewBuilds":   "allow",
		"DeleteBuilds": "deny",
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(buildDefinitionPermissionsNode, "build_definition_id", strconv.Itoa(definitionID)),
					checkBuildDefinitionPermissionsLive(buildDefinitionPermissionsNode, false, map[string]string{
						"ViewBuilds":   "allow",
						"DeleteBuilds": "deny",
					}),
				),
			},
			{
				PreConfig: func() {
					deleteBuildDefinitionPermissionsExternalDefinition(t, projectID, definitionID)
				},
				RefreshState: true,
				// the refresh drops the resource, so the plan that follows wants to create it again
				ExpectNonEmptyPlan: true,
				Check: func(s *terraform.State) error {
					if _, ok := s.RootModule().Resources[buildDefinitionPermissionsNode]; ok {
						return fmt.Errorf("%s is still in state although its build definition %d is gone", buildDefinitionPermissionsNode, definitionID)
					}
					return nil
				},
			},
		},
	})
}

// TestAccBuildDefinitionPermissions_InvalidPermissionValue is rejected at plan time.
func TestAccBuildDefinitionPermissions_InvalidPermissionValue(t *testing.T) {
	definitionName := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclBuildDefinitionPermissionsConfig(definitionName, `\`, nil, map[string]string{"ViewBuilds": "maybe"}),
				ExpectError: regexp.MustCompile(`value must be one of`),
				PlanOnly:    true,
			},
		},
	})
}
