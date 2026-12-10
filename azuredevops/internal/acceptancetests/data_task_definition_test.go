//go:build (all || data_task_definition) && !exclude_data_task_definition

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// taskDefinitionDataPowerShellID is the id of the built-in PowerShell task.
const taskDefinitionDataPowerShellID = "e213ff0f-5d5c-4791-802d-52ea3e7be1f1"

func hclTaskDefinitionDataSource() string {
	return fmt.Sprintf(`
data "betterado_task_definition" "latest" {
  task_id = %[1]q
}

data "betterado_task_definition" "pinned" {
  task_id = %[1]q
  version = data.betterado_task_definition.latest.version
}
`, taskDefinitionDataPowerShellID)
}

// TestAccTaskDefinitionDataSource_builtinTask reads the built-in PowerShell task,
// at its latest version and at that version named explicitly.
func TestAccTaskDefinitionDataSource_builtinTask(t *testing.T) {
	latest := "data.betterado_task_definition.latest"
	pinned := "data.betterado_task_definition.pinned"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTaskDefinitionDataSource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(latest, "task_id", taskDefinitionDataPowerShellID),
					resource.TestCheckResourceAttr(latest, "name", "PowerShell"),
					resource.TestCheckResourceAttr(latest, "friendly_name", "PowerShell"),
					resource.TestCheckResourceAttr(latest, "definition_type", "task"),
					resource.TestCheckResourceAttr(latest, "category", "Utility"),
					resource.TestCheckResourceAttr(latest, "server_owned", "true"),
					resource.TestCheckResourceAttr(latest, "contents_uploaded", "true"),
					resource.TestCheckResourceAttrSet(latest, "version"),
					resource.TestCheckResourceAttrSet(latest, "icon_url"),
					resource.TestCheckResourceAttrSet(latest, "inputs.#"),
					testutils.CheckNestedKeyExistsWithValue(latest, "name", "targetType"),
					resource.TestCheckResourceAttrSet(latest, "execution_handlers.#"),
					resource.TestCheckResourceAttrPair(pinned, "version", latest, "version"),
					resource.TestCheckResourceAttrPair(pinned, "id", latest, "id"),
					resource.TestCheckResourceAttrPair(pinned, "description", latest, "description"),
					checkTaskDefinitionMatchesTheService(latest),
				),
			},
			// Idempotency: no perpetual diff.
			{
				Config:             hclTaskDefinitionDataSource(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func checkTaskDefinitionMatchesTheService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s is not in the state", tfNode)
		}
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		version := res.Primary.Attributes["version"]
		def, err := clients.TaskAgentOrgExtrasClient.GetTaskDefinition(context.Background(), uuid.MustParse(taskDefinitionDataPowerShellID), version)
		if err != nil {
			return fmt.Errorf("reading version %s of the task: %w", version, err)
		}
		if def.Inputs == nil || res.Primary.Attributes["inputs.#"] != fmt.Sprint(len(*def.Inputs)) {
			return fmt.Errorf("inputs.# is %s, the service reports another count", res.Primary.Attributes["inputs.#"])
		}
		if def.MinimumAgentVersion == nil || res.Primary.Attributes["minimum_agent_version"] != *def.MinimumAgentVersion {
			return fmt.Errorf("minimum_agent_version does not match the service")
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-task-definition",
			fmt.Sprintf("%s/_apis/distributedtask/tasks/%s/%s?api-version=7.1-preview.1", orgURL, taskDefinitionDataPowerShellID, version), def)
		return nil
	}
}
