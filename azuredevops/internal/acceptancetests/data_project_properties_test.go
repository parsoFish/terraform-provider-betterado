//go:build (all || data_project_properties) && !exclude_data_project_properties

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const projectPropertiesTagKeyPrefix = "Microsoft.TeamFoundation.Project.Tag."

// TestAccProjectProperties_dataSource reads the system properties of the standing-demo
// project through the bulk route and compares them with the per-project route.
func TestAccProjectProperties_dataSource(t *testing.T) {
	tfNode := "data.betterado_project_properties.test"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccProjectPropertiesDataSource_basic only reads: it never writes to the
// betterado-standing-demo fixture project.
func TestAccProjectPropertiesDataSource_basic(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	testutils.PreCheck(t, nil)
	projectID := ResolveFixtureProjectID(t)
	dataNode := "data.betterado_project_properties.test"
	filteredNode := "data.betterado_project_properties.filtered"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclProjectPropertiesStandingDemo(`["System.CurrentProcessTemplateId", "System.ProcessTemplateType"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "projects.%", "1"),
					resource.TestMatchResourceAttr(tfNode, "id", regexp.MustCompile(`^project-properties#`)),
					checkProjectPropertiesMatchTheProjectRoute(tfNode, []string{"System.CurrentProcessTemplateId", "System.ProcessTemplateType"}),
				),
			},
			{
				Config:             hclProjectPropertiesStandingDemo(`["System.CurrentProcessTemplateId", "System.ProcessTemplateType"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// A wildcard filter that matches nothing leaves the project with an empty map.
				Config: hclProjectPropertiesStandingDemo(`["Nothing.Matches.This.*"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "projects.%", "1"),
					checkProjectPropertiesEmptyForStandingDemo(tfNode),
				Config: hclProjectPropertiesDataSource(projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataNode, "id", projectID),
					resource.TestCheckResourceAttr(dataNode, "project_id", projectID),
					resource.TestCheckResourceAttrSet(dataNode, "properties.System.ProcessTemplateType"),
					resource.TestCheckResourceAttrSet(dataNode, "properties.System.SourceControlGitEnabled"),
					resource.TestCheckResourceAttrSet(dataNode, "properties.System.Microsoft.TeamFoundation.Team.Count"),
					resource.TestCheckResourceAttrSet(dataNode, "properties.System.Microsoft.TeamFoundation.Team.Default"),
					// The filter narrows the request to the matching names.
					resource.TestCheckResourceAttr(filteredNode, "properties.%", "1"),
					resource.TestCheckResourceAttrPair(filteredNode, "properties.System.ProcessTemplateType", dataNode, "properties.System.ProcessTemplateType"),
				),
			},
		},
	})
}

// TestAccProjectProperties_dataSource_twoProjects reads a custom property of a project
// the test creates (a project tag is a project property) together with a system
// property of the standing-demo project, in one call.
func TestAccProjectProperties_dataSource_twoProjects(t *testing.T) {
	name := testutils.GenerateResourceName()
	tfNode := "data.betterado_project_properties.test"
	tagKey := projectPropertiesTagKeyPrefix + "core04tag"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclProjectPropertiesTwoProjects(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "projects.%", "2"),
					checkProjectPropertiesTagOfCreatedProject(tfNode, tagKey),
				),
			},
			{
				Config:             hclProjectPropertiesTwoProjects(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccProjectProperties_dataSource_unknownProject holds that a project that does not
// exist is an error, not an empty result.
func TestAccProjectProperties_dataSource_unknownProject(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_project_properties" "test" {
  project_ids = ["00000000-0000-0000-0000-000000000001"]
}
`,
				ExpectError: regexp.MustCompile(`(?s)reading project properties.*VS800075`),
			},
			{
				Config: `
data "betterado_project_properties" "test" {
  project_ids = ["not-a-uuid"]
}
`,
				ExpectError: regexp.MustCompile(`must be a project id`),
			},
		},
	})
}

func hclProjectPropertiesStandingDemo(keys string) string {
	return fmt.Sprintf(`
data "betterado_project" "demo" {
  name = %q
}

data "betterado_project_properties" "test" {
  project_ids = [data.betterado_project.demo.project_id]
  keys        = %s
}
`, SharedFixtureProjectName, keys)
}

func hclProjectPropertiesTwoProjects(name string) string {
	return fmt.Sprintf(`
data "betterado_project" "demo" {
  name = %q
}

resource "betterado_project" "test" {
  name = %q
}

resource "betterado_project_tags" "test" {
  project_id = betterado_project.test.id
  tags       = ["core04tag"]
}

data "betterado_project_properties" "test" {
  project_ids = [data.betterado_project.demo.project_id, betterado_project.test.id]
  keys        = ["System.CurrentProcessTemplateId", "%s*"]
  depends_on  = [betterado_project_tags.test]
}
`, SharedFixtureProjectName, name, projectPropertiesTagKeyPrefix)
}

// checkProjectPropertiesMatchTheProjectRoute compares the data source's properties of the
// standing-demo project with the per-project properties route, for the given keys.
func checkProjectPropertiesMatchTheProjectRoute(tfNode string, keys []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		projectID, err := uuid.Parse(rs.Primary.Attributes["project_ids.0"])
		if err != nil {
			return fmt.Errorf("project_ids.0: %w", err)
		}
		clients, err := buildTestClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		api, err := clients.CoreClient.GetProjectProperties(clients.Ctx, core.GetProjectPropertiesArgs{ProjectId: &projectID, Keys: &keys})
		if err != nil {
			return fmt.Errorf("reading project properties: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-project-properties",
			fmt.Sprintf("%s/_apis/projectsproperties?projectIds=%s&properties=%s&api-version=7.1-preview.1", os.Getenv("AZDO_ORG_SERVICE_URL"), projectID, keys[0]), api)
		if api == nil || len(*api) != len(keys) {
			return fmt.Errorf("the project route returned %v properties, want %d", api, len(keys))
		}
		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("projects.%s.properties.%%", projectID), fmt.Sprint(len(*api))),
		}
		for _, p := range *api {
			if p.Name == nil {
				continue
			}
			checks = append(checks, resource.TestCheckResourceAttr(tfNode,
				fmt.Sprintf("projects.%s.properties.%s", projectID, *p.Name), fmt.Sprint(p.Value)))
		}
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}

func checkProjectPropertiesEmptyForStandingDemo(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		return resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("projects.%s.properties.%%", rs.Primary.Attributes["project_ids.0"]), "0")(s)
	}
}

// checkProjectPropertiesTagOfCreatedProject asserts the created project carries the tag
// property and the standing-demo project its process template id, and that both match
// the per-project route.
func checkProjectPropertiesTagOfCreatedProject(tfNode, tagKey string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		project, ok := s.RootModule().Resources["betterado_project.test"]
		if !ok {
			return fmt.Errorf("betterado_project.test not found in state")
		}
		demo, ok := s.RootModule().Resources["data.betterado_project.demo"]
		if !ok {
			return fmt.Errorf("data.betterado_project.demo not found in state")
		}
		projectID, err := uuid.Parse(project.Primary.ID)
		if err != nil {
			return err
		}
		clients, err := buildTestClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		api, err := clients.CoreClient.GetProjectProperties(clients.Ctx, core.GetProjectPropertiesArgs{ProjectId: &projectID, Keys: &[]string{tagKey}})
		if err != nil {
			return fmt.Errorf("reading the created project's properties: %w", err)
		}
		if api == nil || len(*api) != 1 {
			return fmt.Errorf("the project route returned %v for %s, want exactly one", api, tagKey)
		}
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("projects.%s.properties.%%", projectID), "2"),
			resource.TestCheckResourceAttr(tfNode, fmt.Sprintf("projects.%s.properties.%s", projectID, tagKey), fmt.Sprint((*api)[0].Value)),
			resource.TestCheckResourceAttrSet(tfNode, fmt.Sprintf("projects.%s.properties.System.CurrentProcessTemplateId", projectID)),
			resource.TestCheckResourceAttrSet(tfNode, fmt.Sprintf("projects.%s.properties.System.CurrentProcessTemplateId", demo.Primary.ID)),
		)(s)
	}
func hclProjectPropertiesDataSource(projectID string) string {
	return fmt.Sprintf(`
data "betterado_project_properties" "test" {
  project_id = %[1]q
}

data "betterado_project_properties" "filtered" {
  project_id = %[1]q
  keys       = ["System.ProcessTemplateT*"]
}
`, projectID)
}
