//go:build (all || resource_task_group) && !exclude_resource_task_group

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// hclTaskGroupPlanCase is a task group configuration that differs from a valid one
// in the fields a case supplies: the project reference, the name, the version and the tasks.
func hclTaskGroupPlanCase(projectID, name, version, tasks string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[5]q
}

resource "betterado_task_group" "test" {
  project_id    = %[1]s
  name          = %[2]q
  friendly_name = "plan case"
  category      = "Build"
  %[3]s
  task = %[4]s
}
`, projectID, name, version, tasks, SharedFixtureProjectName)
}

const (
	taskGroupPlanCaseProject = "data.betterado_project.test.id"
	taskGroupPlanCaseVersion = "version = [{ major = 1, minor = 0, patch = 0 }]"
	taskGroupPlanCaseTask    = `[{ display_name = "Echo Step", task_id = "d9bafed4-0b18-4f58-968d-86655b4d2ce9", task_version = "2.*" }]`
)

// TestAccTaskGroup_planValidators proves the plan-time constraints the SDKv2
// resource had are enforced again: every case is rejected before anything is created.
func TestAccTaskGroup_planValidators(t *testing.T) {
	name := testutils.GenerateResourceName()
	notBlank := regexp.MustCompile(`must\s+not\s+be\s+empty\s+or\s+consist\s+only\s+of\s+whitespace`)
	notUUID := regexp.MustCompile(`must\s+be\s+a\s+valid\s+UUID`)

	cases := []struct {
		label   string
		config  string
		wantErr *regexp.Regexp
	}{
		{"blank name", hclTaskGroupPlanCase(taskGroupPlanCaseProject, "   ", taskGroupPlanCaseVersion, taskGroupPlanCaseTask), notBlank},
		{"project_id not a UUID", hclTaskGroupPlanCase(`"not-a-uuid"`, name, taskGroupPlanCaseVersion, taskGroupPlanCaseTask), notUUID},
		{"no tasks", hclTaskGroupPlanCase(taskGroupPlanCaseProject, name, taskGroupPlanCaseVersion, "[]"), regexp.MustCompile(`(?s)task.*at\s+least\s+1`)},
		{"blank task display_name", hclTaskGroupPlanCase(taskGroupPlanCaseProject, name, taskGroupPlanCaseVersion,
			`[{ display_name = " ", task_id = "d9bafed4-0b18-4f58-968d-86655b4d2ce9", task_version = "2.*" }]`), notBlank},
		{"task_id not a UUID", hclTaskGroupPlanCase(taskGroupPlanCaseProject, name, taskGroupPlanCaseVersion,
			`[{ display_name = "Echo Step", task_id = "echo", task_version = "2.*" }]`), notUUID},
		{"blank task_version", hclTaskGroupPlanCase(taskGroupPlanCaseProject, name, taskGroupPlanCaseVersion,
			`[{ display_name = "Echo Step", task_id = "d9bafed4-0b18-4f58-968d-86655b4d2ce9", task_version = "" }]`), notBlank},
		{"empty version list", hclTaskGroupPlanCase(taskGroupPlanCaseProject, name, "version = []", taskGroupPlanCaseTask), regexp.MustCompile(`(?s)version.*(at\s+least|between)`)},
		{"two versions", hclTaskGroupPlanCase(taskGroupPlanCaseProject, name,
			"version = [{ major = 1, minor = 0, patch = 0 }, { major = 2, minor = 0, patch = 0 }]", taskGroupPlanCaseTask), regexp.MustCompile(`(?s)version.*(at\s+most|between)`)},
		{"negative major", hclTaskGroupPlanCase(taskGroupPlanCaseProject, name, "version = [{ major = -1, minor = 0, patch = 0 }]", taskGroupPlanCaseTask), regexp.MustCompile(`at\s+least\s+0`)},
		{"negative minor", hclTaskGroupPlanCase(taskGroupPlanCaseProject, name, "version = [{ major = 1, minor = -2, patch = 0 }]", taskGroupPlanCaseTask), regexp.MustCompile(`at\s+least\s+0`)},
		{"negative patch", hclTaskGroupPlanCase(taskGroupPlanCaseProject, name, "version = [{ major = 1, minor = 0, patch = -3 }]", taskGroupPlanCaseTask), regexp.MustCompile(`at\s+least\s+0`)},
	}

	steps := make([]resource.TestStep, len(cases))
	for i, c := range cases {
		steps[i] = resource.TestStep{Config: c.config, PlanOnly: true, ExpectError: c.wantErr}
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps:                    steps,
	})
}
