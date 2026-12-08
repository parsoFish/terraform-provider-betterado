//go:build (all || data_identity_groups) && !exclude_data_identity_groups

package acceptancetests

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// identityGroupsBuiltInGroup names a built-in group of the shared project. Built-in
// groups exist in every project, so the tests need no group of their own.
func identityGroupsBuiltInGroup(name string) string {
	return fmt.Sprintf("[%s]\\%s", SharedFixtureProjectName, name)
}

// identityGroupsFind returns the state prefix ("groups.<n>.") of the group with the
// given display name, or an error naming the groups that were there.
func identityGroupsFind(attrs map[string]string, groupName string) (string, error) {
	count, err := strconv.Atoi(attrs["groups.#"])
	if err != nil {
		return "", fmt.Errorf("groups.# is not a number: %q", attrs["groups.#"])
	}
	seen := make([]string, 0, count)
	for i := range count {
		prefix := fmt.Sprintf("groups.%d.", i)
		if attrs[prefix+"name"] == groupName {
			return prefix, nil
		}
		seen = append(seen, attrs[prefix+"name"])
	}
	return "", fmt.Errorf("group %q is not in the data source; it holds %v", groupName, seen)
}

// identityGroupsCheckGroup runs check against the attributes of one group of the data source.
func identityGroupsCheckGroup(tfNode, groupName string, check func(attrs map[string]string, prefix string) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		prefix, err := identityGroupsFind(rs.Primary.Attributes, groupName)
		if err != nil {
			return err
		}
		return check(rs.Primary.Attributes, prefix)
	}
}

// identityGroupsAttrEquals fails unless attribute key (below the group's prefix) equals want.
func identityGroupsAttrEquals(attrs map[string]string, prefix, key, want string) error {
	if got := attrs[prefix+key]; got != want {
		return fmt.Errorf("%s%s = %q, want %q", prefix, key, got, want)
	}
	return nil
}

func hclIdentityGroupsDataSourceConfig(extra string) string {
	return fmt.Sprintf(`
data "betterado_project" "shared" {
  name = %[1]q
}

data "betterado_identity_groups" "test" {
  project_id = data.betterado_project.shared.id
%[2]s
}
`, SharedFixtureProjectName, extra)
}

// TestAccIdentityGroupsDataSource reads the shared project's groups with membership
// (query_membership) and the whole property bag, then drops the membership.
func TestAccIdentityGroupsDataSource(t *testing.T) {
	tfNode := "data.betterado_identity_groups.test"
	validUsers := identityGroupsBuiltInGroup("Project Valid Users")
	withMembership := hclIdentityGroupsDataSourceConfig(`
  query_membership = "Direct"
  properties       = ["*"]
`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: withMembership,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "project_id"),
					resource.TestCheckResourceAttr(tfNode, "query_membership", "Direct"),
					resource.TestCheckResourceAttr(tfNode, "properties.#", "1"),
					resource.TestCheckResourceAttrSet(tfNode, "groups.#"),
					identityGroupsCheckGroup(tfNode, validUsers, func(attrs map[string]string, prefix string) error {
						// Every project member is in Project Valid Users and the group sits in a parent group.
						if members, _ := strconv.Atoi(attrs[prefix+"members.#"]); members < 1 {
							return fmt.Errorf("%smembers.# = %q, want at least 1 with query_membership = Direct", prefix, attrs[prefix+"members.#"])
						}
						if err := identityGroupsAttrEquals(attrs, prefix, "member_ids.#", attrs[prefix+"members.#"]); err != nil {
							return err
						}
						if parents, _ := strconv.Atoi(attrs[prefix+"member_of.#"]); parents < 1 {
							return fmt.Errorf("%smember_of.# = %q, want at least 1", prefix, attrs[prefix+"member_of.#"])
						}
						return identityGroupsAttrEquals(attrs, prefix, "properties.SchemaClassName", "Group")
					}),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             withMembership,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: without query_membership the service returns no membership.
			{
				Config: hclIdentityGroupsDataSourceConfig(`query_membership = "None"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "query_membership", "None"),
					identityGroupsCheckGroup(tfNode, validUsers, func(attrs map[string]string, prefix string) error {
						if members, _ := strconv.Atoi(attrs[prefix+"members.#"]); members != 0 {
							return fmt.Errorf("%smembers.# = %q, want 0 with query_membership = None", prefix, attrs[prefix+"members.#"])
						}
						return nil
					}),
				),
			},
		},
	})
}

// TestAccIdentityGroupsDataSource_Filters sets the recurse flag to a non-default value and
// asks for a named property-bag entry.
func TestAccIdentityGroupsDataSource_Filters(t *testing.T) {
	tfNode := "data.betterado_identity_groups.test"
	buildAdmins := identityGroupsBuiltInGroup("Build Administrators")
	filtered := hclIdentityGroupsDataSourceConfig(`
  recurse    = true
  properties = ["Description"]
`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: filtered,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "recurse", "true"),
					resource.TestCheckResourceAttr(tfNode, "properties.0", "Description"),
					identityGroupsCheckGroup(tfNode, buildAdmins, func(attrs map[string]string, prefix string) error {
						// The live service returns the whole property bag whichever names are asked
						// for; the filter is passed through, and the requested entry must be in it.
						if _, ok := attrs[prefix+"properties.Description"]; !ok {
							return fmt.Errorf("%sproperties holds no Description entry", prefix)
						}
						return nil
					}),
				),
			},
			{
				Config:             filtered,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: the filters unset again.
			{
				Config: hclIdentityGroupsDataSourceConfig(`recurse = false`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "recurse", "false"),
					resource.TestCheckNoResourceAttr(tfNode, "properties.#"),
				),
			},
		},
	})
}

// TestAccIdentityGroupsDataSource_IncludeDeleted reads the deleted-groups listing of a project
// of its own. The shared project has more than a thousand deleted groups (every fixture group
// ever removed from it), which the test harness cannot hold in one state, so it needs its own.
func TestAccIdentityGroupsDataSource_IncludeDeleted(t *testing.T) {
	projectName := testutils.GenerateResourceName()
	tfNode := "data.betterado_identity_groups.test"
	hcl := func(deleted bool) string {
		return fmt.Sprintf(`
resource "betterado_project" "test" {
  name = %[1]q
}

data "betterado_identity_groups" "test" {
  project_id      = betterado_project.test.id
  include_deleted = %[2]t
}
`, projectName, deleted)
	}
	projectAdmins := fmt.Sprintf("[%s]\\Project Administrators", projectName)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				// The service lists only the deleted groups with deleted=true: the live built-in
				// groups of a project that has just been created are not among them.
				Config: hcl(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "include_deleted", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "groups.#"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[tfNode]
						if _, err := identityGroupsFind(rs.Primary.Attributes, projectAdmins); err == nil {
							return fmt.Errorf("live group %q listed with include_deleted = true", projectAdmins)
						}
						return nil
					},
				),
			},
			{
				Config:             hcl(true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: the live groups.
			{
				Config: hcl(false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "include_deleted", "false"),
					identityGroupsCheckGroup(tfNode, projectAdmins, func(attrs map[string]string, prefix string) error {
						return identityGroupsAttrEquals(attrs, prefix, "is_container", "true")
					}),
				),
			},
		},
	})
}

// TestAccIdentityGroupsDataSource_InvalidInputIsRejectedAtPlan checks the validators.
func TestAccIdentityGroupsDataSource_InvalidInputIsRejectedAtPlan(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_identity_groups" "test" {
  project_id = "not-a-uuid"
}
`,
				ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`),
			},
			{
				Config:      hclIdentityGroupsDataSourceConfig(`query_membership = "Everything"`),
				ExpectError: regexp.MustCompile(`query_membership`),
			},
		},
	})
}
