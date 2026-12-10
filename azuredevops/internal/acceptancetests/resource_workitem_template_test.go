//go:build (all || resource_workitem_template) && !exclude_resource_workitem_template

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// workItemTemplateAccClient builds an AggregatedClient from the AZDO env vars, for
// the read-back and destroy checks (the provider factories do not expose Meta).
func workItemTemplateAccClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// workItemTemplateAccTeamHCL reads the default team of the shared fixture project.
func workItemTemplateAccTeamHCL() string {
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = "%[1]s"
}

data "betterado_team" "default" {
  project_id = data.betterado_project.project.id
  name       = "%[1]s Team"
}
`, SharedFixtureProjectName)
}

// workItemTemplateAccHCL is a template with fields and a description, in the default team.
func workItemTemplateAccHCL(name, description, title, tags string) string {
	return workItemTemplateAccTeamHCL() + fmt.Sprintf(`
resource "betterado_workitem_template" "test" {
  project_id          = data.betterado_project.project.id
  team_id             = data.betterado_team.default.id
  name                = "%[1]s"
  description         = "%[2]s"
  work_item_type_name = "Task"

  fields = {
    "System.Title" = "%[3]s"
    "System.Tags"  = "%[4]s"
  }
}
`, name, description, title, tags)
}

// workItemTemplateAccHCLBare is a template with neither description nor fields.
func workItemTemplateAccHCLBare(name string) string {
	return workItemTemplateAccTeamHCL() + fmt.Sprintf(`
resource "betterado_workitem_template" "test" {
  project_id          = data.betterado_project.project.id
  team_id             = data.betterado_team.default.id
  name                = "%s"
  work_item_type_name = "Task"
}
`, name)
}

// workItemTemplateAccLive reads the template behind a resource node straight from the API.
func workItemTemplateAccLive(s *terraform.State, node string) (*workitemtracking.WorkItemTemplate, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", node)
	}
	clients, err := workItemTemplateAccClient()
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return nil, err
	}
	project, team := res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"]
	return clients.WorkItemTrackingClient.GetTemplate(context.Background(), workitemtracking.GetTemplateArgs{Project: &project, Team: &team, TemplateId: &id})
}

// workItemTemplateAccCheckLive asserts the live template carries the name, description and the field values, and captures the evidence.
func workItemTemplateAccCheckLive(node, name, description string, fields map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var t *workitemtracking.WorkItemTemplate
		err := testutils.EventuallyGone(func() error {
			var getErr error
			t, getErr = workItemTemplateAccLive(s, node)
			if getErr != nil {
				return getErr
			}
			if converter.ToString(t.Name, "") != name {
				return fmt.Errorf("live template name = %q, want %q", converter.ToString(t.Name, ""), name)
			}
			if converter.ToString(t.Description, "") != description {
				return fmt.Errorf("live template description = %q, want %q", converter.ToString(t.Description, ""), description)
			}
			got := map[string]string{}
			if t.Fields != nil {
				got = *t.Fields
			}
			if len(got) != len(fields) {
				return fmt.Errorf("live template fields = %v, want %v", got, fields)
			}
			for k, v := range fields {
				if got[k] != v {
					return fmt.Errorf("live template field %s = %q, want %q", k, got[k], v)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		if converter.ToString(t.WorkItemTypeName, "") != "Task" {
			return fmt.Errorf("live template work item type = %q, want Task", converter.ToString(t.WorkItemTypeName, ""))
		}
		attrs := s.RootModule().Resources[node].Primary.Attributes
		url := fmt.Sprintf("%s/%s/%s/_apis/wit/templates/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), attrs["project_id"], attrs["team_id"], t.Id)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-workitem_template", url, t)
		return nil
	}
}

// workItemTemplateAccDestroyed asserts every template of the state is gone from the service.
func workItemTemplateAccDestroyed(s *terraform.State) error {
	clients, err := workItemTemplateAccClient()
	if err != nil {
		return fmt.Errorf("building the ADO client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_workitem_template" {
			continue
		}
		id, parseErr := uuid.Parse(res.Primary.ID)
		if parseErr != nil {
			return parseErr
		}
		project, team := res.Primary.Attributes["project_id"], res.Primary.Attributes["team_id"]
		err := testutils.EventuallyGone(func() error {
			_, getErr := clients.WorkItemTrackingClient.GetTemplate(context.Background(), workitemtracking.GetTemplateArgs{Project: &project, Team: &team, TemplateId: &id})
			if getErr == nil {
				return fmt.Errorf("template %s still exists after destroy", id)
			}
			// A template that does not exist is a 400 with this type key, not a 404.
			if utils.ResponseWasNotFound(getErr) || utils.ResponseWasTypeKey(getErr, "WorkItemTemplateNotFoundException") {
				return nil
			}
			return fmt.Errorf("reading template %s after destroy: %w", id, getErr)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// TestAccWorkItemTemplate_basic creates a template in the default team of the
// shared fixture project, updates every attribute in place, drops the optional
// ones, imports it and destroys it.
func TestAccWorkItemTemplate_basic(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()
	node := "betterado_workitem_template.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             workItemTemplateAccDestroyed,
		Steps: []resource.TestStep{
			{
				Config: workItemTemplateAccHCL(name, "first description", "Triage", "triage"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrPair(node, "project_id", "data.betterado_project.project", "id"),
					resource.TestCheckResourceAttrPair(node, "team_id", "data.betterado_team.default", "id"),
					resource.TestCheckResourceAttr(node, "name", name),
					resource.TestCheckResourceAttr(node, "description", "first description"),
					resource.TestCheckResourceAttr(node, "work_item_type_name", "Task"),
					resource.TestCheckResourceAttr(node, "fields.%", "2"),
					resource.TestCheckResourceAttr(node, "fields.System.Title", "Triage"),
					resource.TestCheckResourceAttr(node, "fields.System.Tags", "triage"),
					workItemTemplateAccCheckLive(node, name, "first description", map[string]string{"System.Title": "Triage", "System.Tags": "triage"}),
				),
			},
			{
				Config:             workItemTemplateAccHCL(name, "first description", "Triage", "triage"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[node]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", node)
					}
					return rs.Primary.Attributes["project_id"] + "/" + rs.Primary.Attributes["team_id"] + "/" + rs.Primary.ID, nil
				},
			},
			// Update every updatable attribute in place.
			{
				Config: workItemTemplateAccHCL(renamed, "second description", "Retitled", "retitled"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(node, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "name", renamed),
					resource.TestCheckResourceAttr(node, "description", "second description"),
					resource.TestCheckResourceAttr(node, "fields.System.Title", "Retitled"),
					resource.TestCheckResourceAttr(node, "fields.System.Tags", "retitled"),
					workItemTemplateAccCheckLive(node, renamed, "second description", map[string]string{"System.Title": "Retitled", "System.Tags": "retitled"}),
				),
			},
			{
				Config:             workItemTemplateAccHCL(renamed, "second description", "Retitled", "retitled"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Drop the description and the fields.
			{
				Config: workItemTemplateAccHCLBare(renamed),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "description", ""),
					resource.TestCheckNoResourceAttr(node, "fields.%"),
					workItemTemplateAccCheckLive(node, renamed, "", map[string]string{}),
				),
			},
			{
				Config:             workItemTemplateAccHCLBare(renamed),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
