//go:build all || resource_release_definition_environment_template || data_release_definition_environment_template

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseenvtemplate"
)

const (
	releaseEnvTemplateNode = "betterado_release_definition_environment_template.test"
	// releaseEnvTemplateNoTask is the icon task id of a template whose stage has no task.
	releaseEnvTemplateNoTask = "00000000-0000-0000-0000-000000000000"
)

func releaseEnvTemplateDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// releaseEnvTemplateLive reads the template behind a resource node straight from
// the release API.
func releaseEnvTemplateLive(s *terraform.State, tfNode string) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", tfNode)
	}
	id, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("resource id %q is not a UUID: %w", res.Primary.ID, err)
	}
	projectID := res.Primary.Attributes["project_id"]
	clients, err := releaseEnvTemplateDirectClient()
	if err != nil {
		return nil, err
	}
	return clients.ReleaseEnvTemplateClient.GetTemplate(context.Background(), releaseenvtemplate.GetTemplateArgs{Project: &projectID, TemplateID: &id})
}

// hclReleaseEnvTemplate is a template in the standing fixture project; withTask
// adds a script task to its agent job.
func hclReleaseEnvTemplate(name, description string, daysToKeep int, withTask bool) string {
	task := "[]"
	if withTask {
		task = `[{ display_name = "Run script", task_id = "d9bafed4-0b18-4f58-968d-86655b4d2ce9", version_spec = "2.*", inputs = { script = "echo deploy" } }]`
	}
	return fmt.Sprintf(`
data "betterado_project" "project" {
  name = %[1]q
}

resource "betterado_release_definition_environment_template" "test" {
  project_id  = data.betterado_project.project.id
  name        = %[2]q
  description = %[3]q

  environment = {
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"

      workflow_task = %[5]s
    }]

    retention_policy = [{
      days_to_keep     = %[4]d
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }
}
`, SharedFixtureProjectName, name, description, daysToKeep, task)
}

func releaseEnvTemplateDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// checkReleaseEnvTemplateDestroyed asserts the templates of the test are gone: a
// 404, a template flagged deleted, or an empty answer all count as gone.
func checkReleaseEnvTemplateDestroyed(s *terraform.State) error {
	clients, err := releaseEnvTemplateDirectClient()
	if err != nil {
		return fmt.Errorf("checkReleaseEnvTemplateDestroyed: build client: %w", err)
	}
	for key, res := range s.RootModule().Resources {
		// The data source of the same type reads built-in templates, which are not ours to check.
		if res.Type != "betterado_release_definition_environment_template" || strings.HasPrefix(key, "data.") {
			continue
		}
		id, err := uuid.Parse(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("resource id %q is not a UUID: %w", res.Primary.ID, err)
		}
		projectID := res.Primary.Attributes["project_id"]
		err = testutils.EventuallyGone(func() error {
			tpl, err := clients.ReleaseEnvTemplateClient.GetTemplate(context.Background(), releaseenvtemplate.GetTemplateArgs{Project: &projectID, TemplateID: &id})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return err
			}
			if tpl == nil || tpl.Id == nil || (tpl.IsDeleted != nil && *tpl.IsDeleted) {
				return nil
			}
			return fmt.Errorf("release environment template %s still exists after destroy", id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
