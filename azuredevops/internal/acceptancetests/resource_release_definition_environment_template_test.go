//go:build (all || resource_release_definition_environment_template) && !exclude_resource_release_definition_environment_template

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseenvtemplate"
)

// TestAccReleaseDefinitionEnvironmentTemplate_basic creates a stage template in
// the standing fixture project and checks every attribute against the live API,
// then changes the template. The service has no operation that changes a
// template (a POST that carries an existing id creates a second one), so the
// change must replace it: new id, old template gone.
func TestAccReleaseDefinitionEnvironmentTemplate_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	var firstID string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseEnvTemplateDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseEnvTemplate(name, "created by the acceptance test", 30, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(releaseEnvTemplateNode, "project_id"),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "name", name),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "description", "created by the acceptance test"),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "category", "Custom"),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "icon_task_id", releaseEnvTemplateNoTask),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "can_delete", "true"),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "is_deleted", "false"),
					resource.TestMatchResourceAttr(releaseEnvTemplateNode, "id", regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "environment.name", ""),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "environment.rank", "1"),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "environment.retention_policy.0.days_to_keep", "30"),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "environment.deploy_phase.0.name", "Agent job"),
					rememberReleaseEnvTemplateID(releaseEnvTemplateNode, &firstID),
					captureReleaseEnvTemplateEvidence(releaseEnvTemplateNode),
					checkReleaseEnvTemplateLive(name, "created by the acceptance test", "Custom", releaseEnvTemplateNoTask, 30),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclReleaseEnvTemplate(name, "created by the acceptance test", 30, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Changing the name, the description and the stage replaces the template.
			{
				Config: hclReleaseEnvTemplate(renamed, "replaced by the acceptance test", 45, true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(releaseEnvTemplateNode, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "name", renamed),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "description", "replaced by the acceptance test"),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "environment.retention_policy.0.days_to_keep", "45"),
					resource.TestCheckResourceAttr(releaseEnvTemplateNode, "environment.deploy_phase.0.workflow_task.0.display_name", "Run script"),
					checkReleaseEnvTemplateIDChanged(releaseEnvTemplateNode, &firstID),
					checkReleaseEnvTemplateLive(renamed, "replaced by the acceptance test", "Custom", "", 45),
				),
			},
			{
				Config:             hclReleaseEnvTemplate(renamed, "replaced by the acceptance test", 45, true),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Import by "<project_id>/<template_id>".
			{
				ResourceName:      releaseEnvTemplateNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(releaseEnvTemplateNode),
			},
		},
	})
}

// TestAccReleaseDefinitionEnvironmentTemplate_import imports a template by its
// project-qualified id and rejects a malformed id.
func TestAccReleaseDefinitionEnvironmentTemplate_import(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkReleaseEnvTemplateDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclReleaseEnvTemplate(name, "import test", 30, false),
			},
			{
				ResourceName:      releaseEnvTemplateNode,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testutils.ComputeProjectQualifiedResourceImportID(releaseEnvTemplateNode),
			},
			{
				ResourceName:  releaseEnvTemplateNode,
				ImportState:   true,
				ImportStateId: "not-a-valid-import-id",
				ExpectError:   regexp.MustCompile(`Expected format: <project_id>/<template_id>`),
			},
		},
	})
}

// rememberReleaseEnvTemplateID stores the id of the template behind a resource node.
func rememberReleaseEnvTemplateID(tfNode string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		*into = res.Primary.ID
		return nil
	}
}

// checkReleaseEnvTemplateIDChanged asserts the resource now holds a different
// template than the remembered one, and that the remembered one is gone.
func checkReleaseEnvTemplateIDChanged(tfNode string, previous *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		if res.Primary.ID == *previous {
			return fmt.Errorf("template id is still %s: the change did not replace the template", *previous)
		}
		oldID, err := uuid.Parse(*previous)
		if err != nil {
			return fmt.Errorf("remembered id %q is not a UUID: %w", *previous, err)
		}
		clients, err := releaseEnvTemplateDirectClient()
		if err != nil {
			return err
		}
		projectID := res.Primary.Attributes["project_id"]
		_, err = clients.ReleaseEnvTemplateClient.GetTemplate(context.Background(), releaseenvtemplate.GetTemplateArgs{Project: &projectID, TemplateID: &oldID})
		if err == nil {
			return fmt.Errorf("the replaced template %s still exists", oldID)
		}
		if !utils.ResponseWasNotFound(err) {
			return fmt.Errorf("reading the replaced template %s: %w", oldID, err)
		}
		return nil
	}
}

// checkReleaseEnvTemplateLive asserts what the release API itself holds for the
// template behind the resource.
func checkReleaseEnvTemplateLive(name, description, category, iconTaskID string, daysToKeep int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		tpl, err := releaseEnvTemplateLive(s, releaseEnvTemplateNode)
		if err != nil {
			return err
		}
		got := map[string]string{
			"name":        releaseEnvTemplateDeref(tpl.Name),
			"description": releaseEnvTemplateDeref(tpl.Description),
			"category":    releaseEnvTemplateDeref(tpl.Category),
		}
		want := map[string]string{"name": name, "description": description, "category": category}
		for k, w := range want {
			if got[k] != w {
				return fmt.Errorf("live template %s = %q, want %q", k, got[k], w)
			}
		}
		if iconTaskID != "" && (tpl.IconTaskId == nil || tpl.IconTaskId.String() != iconTaskID) {
			return fmt.Errorf("live template iconTaskId = %v, want %s", tpl.IconTaskId, iconTaskID)
		}
		if tpl.Environment == nil {
			return fmt.Errorf("live template has no environment")
		}
		if tpl.Environment.RetentionPolicy == nil || tpl.Environment.RetentionPolicy.DaysToKeep == nil || *tpl.Environment.RetentionPolicy.DaysToKeep != daysToKeep {
			return fmt.Errorf("live template retention policy = %+v, want %d days", tpl.Environment.RetentionPolicy, daysToKeep)
		}
		return nil
	}
}

// captureReleaseEnvTemplateEvidence stores a real GET of the template as live
// evidence. Best-effort: a capture failure never fails the test.
func captureReleaseEnvTemplateEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		tpl, err := releaseEnvTemplateLive(s, tfNode)
		if err != nil || tpl == nil {
			return nil
		}
		res := s.RootModule().Resources[tfNode]
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		vsrm := strings.Replace(orgURL, "dev.azure.com", "vsrm.dev.azure.com", 1)
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/environmenttemplates?templateId=%s&api-version=7.1", vsrm, res.Primary.Attributes["project_id"], res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-release_definition_environment_template", url, tpl)
		return nil
	}
}
