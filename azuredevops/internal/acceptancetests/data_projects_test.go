//go:build (all || data_projects) && !exclude_data_projects

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccProjects_dataSource exercises the framework data.betterado_projects data source
// by listing projects filtered by the betterado-standing-demo name. No new project is
// created — the org is at the 1000-project cap.
func TestAccProjects_dataSource(t *testing.T) {
	tfNode := "data.betterado_projects.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclProjectsDataSourceByName(SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "projects.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "projects.0.name", SharedFixtureProjectName),
					checkProjectsDataSourceListFields(tfNode),
				),
			},
			{
				Config:             hclProjectsDataSourceByName(SharedFixtureProjectName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccProjects_DataSource_SingleProject verifies that data.betterado_projects returns
// exactly 1 project when filtered by an existing project name. Uses the standing-demo
// project so no new project is created.
func TestAccProjects_DataSource_SingleProject(t *testing.T) {
	tfNode := "data.betterado_projects.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclProjectsDataSourceByName(SharedFixtureProjectName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "projects.#", "1"),
				),
			},
		},
	})
}

// TestAccProjects_DataSource_EmptyResult verifies that data.betterado_projects returns
// 0 projects for a name that doesn't exist.
func TestAccProjects_DataSource_EmptyResult(t *testing.T) {
	tfNode := "data.betterado_projects.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclDataSourceProjectsEmptyResult(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "projects.#", "0"),
				),
			},
		},
	})
}

// hclProjectsDataSourceByName lists projects filtered by name using the framework
// data source.
func hclProjectsDataSourceByName(name string) string {
	return fmt.Sprintf(`
data "betterado_projects" "test" {
  name = %q
}
`, name)
}

func hclDataSourceProjectsEmptyResult() string {
	return `
data "betterado_projects" "test" {
  name  = "invalid_name_that_does_not_exist_xyz"
  state = "wellFormed"
}
`
}

// checkProjectsDataSourceListFields asserts the list fields of the standing-demo project
// against what the service returns for the same project: description, visibility and
// the default team image URL by value, revision and update time by shape, and the empty
// abbreviation of a project that has none.
func checkProjectsDataSourceListFields(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := buildTestClient()
		if err != nil {
			return fmt.Errorf("checkProjectsDataSourceListFields: build client: %w", err)
		}
		top := 500
		withImage := true
		page, err := clients.CoreClient.GetProjects(context.Background(), core.GetProjectsArgs{Top: &top, GetDefaultTeamImageUrl: &withImage})
		if err != nil {
			return fmt.Errorf("listing projects: %w", err)
		}
		var api *core.TeamProjectReference
		for i := range page.Value {
			if page.Value[i].Name != nil && *page.Value[i].Name == SharedFixtureProjectName {
				api = &page.Value[i]
				break
			}
		}
		if api == nil {
			return fmt.Errorf("project %q is not in the first %d projects of the list", SharedFixtureProjectName, top)
		}
		url := os.Getenv("AZDO_ORG_SERVICE_URL") + "/_apis/projects?getDefaultTeamImageUrl=true&api-version=7.1-preview.4"
		_ = testutils.CaptureLiveEvidence("acceptance-data-projects", url, api)

		want := map[string]string{"abbreviation": ""}
		if api.Description != nil {
			want["description"] = *api.Description
		}
		if api.Visibility != nil {
			want["visibility"] = strings.ToLower(string(*api.Visibility))
		}
		if api.DefaultTeamImageUrl != nil {
			want["default_team_image_url"] = *api.DefaultTeamImageUrl
		}
		if api.Abbreviation != nil {
			want["abbreviation"] = *api.Abbreviation
		}
		checks := []resource.TestCheckFunc{
			resource.TestMatchResourceAttr(tfNode, "projects.0.revision", regexp.MustCompile(`^[0-9]+$`)),
			resource.TestMatchResourceAttr(tfNode, "projects.0.last_update_time", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T[0-9:.]+Z$`)),
			resource.TestCheckResourceAttrSet(tfNode, "projects.0.visibility"),
		}
		for attr, value := range want {
			checks = append(checks, resource.TestCheckResourceAttr(tfNode, "projects.0."+attr, value))
		}
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}
