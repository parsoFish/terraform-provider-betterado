//go:build (all || data_task_definitions) && !exclude_data_task_definitions

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
)

// taskDefinitionsDataSourceMinimumTasks is far below what the service lists and far above an empty
// or truncated answer.
const taskDefinitionsDataSourceMinimumTasks = 50

// TestAccTaskDefinitionsDataSource_basic lists the task catalogue of the organisation, narrows it by
// name and by hub, and checks the entries against the built-in Bash task.
func TestAccTaskDefinitionsDataSource_basic(t *testing.T) {
	all := "data.betterado_task_definitions.all"
	bash := "data.betterado_task_definitions.bash"
	release := "data.betterado_task_definitions.release"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclTaskDefinitionsDataSource(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(all, "id", "task-definitions"),
					taskDefinitionsAtLeast(all, taskDefinitionsDataSourceMinimumTasks),

					// the built-in Bash task, in every version the service serves
					taskDefinitionsEveryEntryNamed(bash, "Bash"),
					resource.TestCheckResourceAttr(bash, "task_definitions.0.id", "6c731c3c-3c68-459a-a5c9-bde6e6595b5b"),
					resource.TestCheckResourceAttr(bash, "task_definitions.0.definition_type", "task"),
					resource.TestCheckResourceAttrSet(bash, "task_definitions.0.friendly_name"),
					resource.TestCheckResourceAttrSet(bash, "task_definitions.0.description"),
					resource.TestCheckResourceAttrSet(bash, "task_definitions.0.category"),
					resource.TestMatchResourceAttr(bash, "task_definitions.0.version", regexp.MustCompile(`^\d+\.\d+\.\d+$`)),
					resource.TestCheckResourceAttrSet(bash, "task_definitions.0.visibility.#"),
					resource.TestCheckResourceAttrSet(bash, "task_definitions.0.runs_on.#"),
					checkTaskDefinitionsListBash(),
					checkTaskDefinitionsHoldBash(),

					taskDefinitionsEveryEntryVisibleIn(release, "Release"),
					taskDefinitionsAtLeast(release, 1),
					taskDefinitionsFewer(release, all),
				),
			},
			{
				Config:             hclTaskDefinitionsDataSource(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclTaskDefinitionsDataSource() string {
	return `
data "betterado_task_definitions" "all" {}

data "betterado_task_definitions" "bash" {
  name = "bash"
}

data "betterado_task_definitions" "release" {
  visibility  = ["Release"]
  scope_local = false
}
`
}

func taskDefinitionsAtLeast(node string, minimum int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		got, err := strconv.Atoi(res.Primary.Attributes["task_definitions.#"])
		if err != nil {
			return fmt.Errorf("task_definitions.# of %s: %v", node, err)
		}
		if got < minimum {
			return fmt.Errorf("%s lists %d task definitions, want at least %d", node, got, minimum)
		}
		return nil
	}
}

// taskDefinitionsFewer checks the narrowed list holds fewer entries than the whole catalogue, so the
// filter did something.
func taskDefinitionsFewer(narrow, whole string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		counts := map[string]int{}
		for _, node := range []string{narrow, whole} {
			res, ok := s.RootModule().Resources[node]
			if !ok {
				return fmt.Errorf("%s not found in the state", node)
			}
			n, err := strconv.Atoi(res.Primary.Attributes["task_definitions.#"])
			if err != nil {
				return fmt.Errorf("task_definitions.# of %s: %v", node, err)
			}
			counts[node] = n
		}
		if counts[narrow] >= counts[whole] {
			return fmt.Errorf("%s lists %d task definitions, %s lists %d: the filter removed nothing", narrow, counts[narrow], whole, counts[whole])
		}
		return nil
	}
}

func taskDefinitionsEveryEntryNamed(node, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		seen := 0
		for key, value := range res.Primary.Attributes {
			if strings.HasPrefix(key, "task_definitions.") && strings.HasSuffix(key, ".name") {
				seen++
				if value != name {
					return fmt.Errorf("%s lists a task named %q, want only %q", node, value, name)
				}
			}
		}
		if seen == 0 {
			return fmt.Errorf("%s lists no task named %q", node, name)
		}
		return nil
	}
}

func taskDefinitionsEveryEntryVisibleIn(node, hub string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in the state", node)
		}
		count, err := strconv.Atoi(res.Primary.Attributes["task_definitions.#"])
		if err != nil {
			return fmt.Errorf("task_definitions.# of %s: %v", node, err)
		}
		for i := 0; i < count; i++ {
			visible := false
			hubs, _ := strconv.Atoi(res.Primary.Attributes[fmt.Sprintf("task_definitions.%d.visibility.#", i)])
			for j := 0; j < hubs; j++ {
				if res.Primary.Attributes[fmt.Sprintf("task_definitions.%d.visibility.%d", i, j)] == hub {
					visible = true
				}
			}
			// a task that declares no visibility shows in every hub
			if hubs > 0 && !visible {
				return fmt.Errorf("%s lists task %s that is not visible in %s", node, res.Primary.Attributes[fmt.Sprintf("task_definitions.%d.name", i)], hub)
			}
		}
		return nil
	}
}

// checkTaskDefinitionsListBash reads the task catalogue straight from the API and checks that it holds the Bash task.
func checkTaskDefinitionsListBash() resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		defs, err := clients.TaskAgentLibraryClient.ListTaskDefinitions(context.Background(), &taskagentlibrary.ListTaskDefinitionsArgs{})
		if err != nil {
			return fmt.Errorf("reading the task definitions: %v", err)
		}
		if defs != nil {
			for _, def := range *defs {
				if def.Name != nil && *def.Name == "Bash" {
					return nil
				}
			}
		}
		return fmt.Errorf("the API lists no Bash task definition")
	}
}

// checkTaskDefinitionsHoldBash reads the task catalogue straight from the API and checks that it
// holds the Bash task.
func checkTaskDefinitionsHoldBash() resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		defs, err := clients.TaskAgentLibraryClient.ListTaskDefinitions(context.Background(), &taskagentlibrary.ListTaskDefinitionsArgs{})
		if err != nil {
			return fmt.Errorf("reading the task definitions: %v", err)
		}
		if defs != nil {
			for _, def := range *defs {
				if def.Name != nil && *def.Name == "Bash" {
					return nil
				}
			}
		}
		return fmt.Errorf("the API lists no Bash task definition")
	}
}
