//go:build (all || resource_build_definition_template) && !exclude_resource_build_definition_template

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildDefinitionTemplate(id, name, description, debug string) string {
	return build03AccProjectHCL() + fmt.Sprintf(`
resource "betterado_build_definition_template" "test" {
  id          = %[1]q
  project_id  = data.betterado_project.fixture.id
  name        = %[2]q
  description = %[3]q
  category    = "Custom"
  template = jsonencode({
    variables = {
      "system.debug" = { value = "%[4]s", allowOverride = true }
    }
    process = {
      type         = 2
      yamlFilename = "azure-pipelines.yml"
    }
    jobAuthorizationScope = "projectCollection"
  })
}

data "betterado_build_definition_template" "test" {
  project_id = data.betterado_project.fixture.id
  id         = betterado_build_definition_template.test.id
}
`, id, name, description, debug)
}

// buildDefinitionTemplateClassicEnvVar names the opt-in variable for organisations that allow classic
// build pipelines. Saving a template is refused ("The classic pipelines are disabled for this project
// / organization") wherever the organisation policy "Disable creation of classic build pipelines" is
// on, whatever the template body is, and changing that policy is not something a test may do.
const buildDefinitionTemplateClassicEnvVar = "AZDO_TEST_CLASSIC_PIPELINES"

// TestAccBuildDefinitionTemplate_basic creates a custom template with an ID of its own, changes its
// name, description and body, imports it, and checks each state against the API. It is skipped
// unless AZDO_TEST_CLASSIC_PIPELINES is set, which says the organisation allows classic pipelines.
func TestAccBuildDefinitionTemplate_basic(t *testing.T) {
	if os.Getenv(buildDefinitionTemplateClassicEnvVar) == "" {
		t.Skipf("%s not set: the organisation disables classic pipelines and the service refuses to save a template there", buildDefinitionTemplateClassicEnvVar)
	}
	id := strings.TrimPrefix(testutils.GenerateResourceName(), "test-acc-")
	name := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	tf := "betterado_build_definition_template.test"
	ds := "data.betterado_build_definition_template.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionTemplateDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionTemplate(id, name, "first description", "false"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "id", id),
					resource.TestCheckResourceAttr(tf, "name", name),
					resource.TestCheckResourceAttr(tf, "description", "first description"),
					resource.TestCheckResourceAttr(tf, "category", "Custom"),
					resource.TestCheckResourceAttr(tf, "can_delete", "true"),
					resource.TestCheckResourceAttrPair(ds, "name", tf, "name"),
					resource.TestCheckResourceAttrPair(ds, "description", tf, "description"),
					resource.TestCheckResourceAttr(ds, "can_delete", "true"),
					resource.TestCheckResourceAttrSet(ds, "template"),
					checkBuildDefinitionTemplateLive(tf, name, "first description", "false"),
				),
			},
			{
				Config:             hclBuildDefinitionTemplate(id, name, "first description", "false"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildDefinitionTemplate(id, renamed, "second description", "true"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "name", renamed),
					resource.TestCheckResourceAttr(tf, "description", "second description"),
					checkBuildDefinitionTemplateLive(tf, renamed, "second description", "true"),
				),
			},
			{
				Config:             hclBuildDefinitionTemplate(id, renamed, "second description", "true"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"template"}, // the import holds the body as the service serves it
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					project, err := build03AccAttr(s, tf, "project_id")
					return project + "/" + id, err
				},
			},
		},
	})
}

// checkBuildDefinitionTemplateLive reads the template behind a resource node from the API.
func checkBuildDefinitionTemplateLive(tfNode, name, description, debug string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := build03AccAttr(s, tfNode, "id")
		if err != nil {
			return err
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		got, err := clients.BuildClient.GetTemplate(context.Background(), build.GetTemplateArgs{
			Project:    converter.String(SharedFixtureProjectName),
			TemplateId: converter.String(id),
		})
		if err != nil {
			return fmt.Errorf("reading template %s: %w", id, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-build-definition-template",
			fmt.Sprintf("%s/%s/_apis/build/definitions/templates/%s?api-version=7.1-preview.3", build03AccOrgURL(), SharedFixtureProjectName, id), got)
		if got.Name == nil || *got.Name != name {
			return fmt.Errorf("template name is %v, want %s", got.Name, name)
		}
		if got.Description == nil || *got.Description != description {
			return fmt.Errorf("template description is %v, want %s", got.Description, description)
		}
		if got.Template == nil || got.Template.Variables == nil {
			return fmt.Errorf("template has no body: %+v", got.Template)
		}
		variable, ok := (*got.Template.Variables)["system.debug"]
		if !ok || variable.Value == nil || *variable.Value != debug {
			return fmt.Errorf("template variable system.debug is %v, want %s", variable.Value, debug)
		}
		return nil
	}
}

// checkBuildDefinitionTemplateDestroyed asserts the template is gone from the service.
func checkBuildDefinitionTemplateDestroyed(s *terraform.State) error {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return err
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_build_definition_template" {
			continue
		}
		id := res.Primary.ID
		err := testutils.EventuallyGone(func() error {
			_, getErr := clients.BuildClient.GetTemplate(context.Background(), build.GetTemplateArgs{
				Project:    converter.String(SharedFixtureProjectName),
				TemplateId: converter.String(id),
			})
			if getErr == nil {
				return fmt.Errorf("template %s still exists", id)
			}
			if utils.ResponseWasNotFound(getErr) || utils.ResponseWasTypeKey(getErr, "DefinitionTemplateNotFoundException") {
				return nil
			}
			return getErr
		})
		if err != nil {
			return err
		}
	}
	return nil
}
