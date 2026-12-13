//go:build (all || data_project) && !exclude_data_project

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccProject_dataSource_withID exercises the framework data.betterado_project data
// source via lookup by project ID. Uses the existing betterado-standing-demo project
// so no new project is created (the ADO org is at the 1000-project cap).
func TestAccProject_dataSource_withID(t *testing.T) {
	tfNode := "data.betterado_project.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		// No CheckDestroy: standing-demo is never deleted.
		Steps: []resource.TestStep{
			{
				Config: hclProjectDataSourceWithIDStandingDemo(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "process_template_id"),
					resource.TestCheckResourceAttr(tfNode, "name", SharedFixtureProjectName),
					resource.TestCheckResourceAttr(tfNode, "version_control", "Git"),
					resource.TestCheckResourceAttr(tfNode, "visibility", "private"),
					resource.TestCheckResourceAttr(tfNode, "work_item_template", "Agile"),
					checkProjectDataSourceDetails(tfNode),
				),
			},
		},
	})
}

// TestAccProject_dataSource_withName exercises the framework data.betterado_project data
// source via lookup by project name. Uses the existing betterado-standing-demo project
// so no new project is created (the ADO org is at the 1000-project cap).
func TestAccProject_dataSource_withName(t *testing.T) {
	tfNode := "data.betterado_project.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		// No CheckDestroy: standing-demo is never deleted.
		Steps: []resource.TestStep{
			{
				Config: hclProjectDataSourceWithNameStandingDemo(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "process_template_id"),
					resource.TestCheckResourceAttr(tfNode, "name", SharedFixtureProjectName),
					resource.TestCheckResourceAttr(tfNode, "version_control", "Git"),
					resource.TestCheckResourceAttr(tfNode, "visibility", "private"),
					resource.TestCheckResourceAttr(tfNode, "work_item_template", "Agile"),
					checkProjectDataSourceDetails(tfNode),
				),
			},
		},
	})
}

// hclProjectDataSourceWithIDStandingDemo looks up betterado-standing-demo by project ID
// (resolved via a data source lookup by name).
func hclProjectDataSourceWithIDStandingDemo() string {
	return fmt.Sprintf(`
# Look up the standing-demo project by name so we get its UUID.
data "betterado_project" "by_name" {
  name = %q
}

# Now look it up by the ID we resolved above.
data "betterado_project" "test" {
  project_id = data.betterado_project.by_name.id
}
`, SharedFixtureProjectName)
}

// hclProjectDataSourceWithNameStandingDemo looks up betterado-standing-demo by name.
func hclProjectDataSourceWithNameStandingDemo() string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %q
}
`, SharedFixtureProjectName)
}

// checkProjectDataSourceDetails asserts the read-only attributes of the standing-demo
// project: its lifecycle state, revision, update time, default team, portal URL and the
// default team's image URL, and the empty abbreviation of a project that has none.
func checkProjectDataSourceDetails(tfNode string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(tfNode, "state", "wellFormed"),
		resource.TestMatchResourceAttr(tfNode, "revision", regexp.MustCompile(`^[0-9]+$`)),
		resource.TestMatchResourceAttr(tfNode, "last_update_time", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T[0-9:.]+Z$`)),
		resource.TestMatchResourceAttr(tfNode, "default_team_id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
		resource.TestCheckResourceAttr(tfNode, "default_team_name", SharedFixtureProjectName+" Team"),
		resource.TestMatchResourceAttr(tfNode, "web_url", regexp.MustCompile(`/`+SharedFixtureProjectName+`$`)),
		resource.TestMatchResourceAttr(tfNode, "default_team_image_url", regexp.MustCompile(`/_apis/GraphProfile/MemberAvatars/`)),
		resource.TestCheckResourceAttr(tfNode, "abbreviation", ""),
	)
}

// TestAccProject_dataSource_lookupValidation holds that exactly one of name and
// project_id is accepted, and that project_id must be a UUID. Every step fails at
// plan time, so nothing is read from the organisation.
func TestAccProject_dataSource_lookupValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      `data "betterado_project" "test" {}`,
				ExpectError: regexp.MustCompile(`(?s)No attribute specified when one \(and only one\) of`),
			},
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name       = %q
  project_id = "11111111-1111-1111-1111-111111111111"
}`, SharedFixtureProjectName),
				ExpectError: regexp.MustCompile(`(?s)2 attributes specified when one \(and only one\) of`),
			},
			{
				Config:      `data "betterado_project" "test" { project_id = "not-a-uuid" }`,
				ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`),
			},
		},
	})
}
