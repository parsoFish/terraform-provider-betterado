//go:build (all || resource_task_group) && !exclude_resource_task_group

package acceptancetests

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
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

// TestAccTaskGroup_planValidators proves the plan-time constraints are
// enforced: every case is rejected before anything is created.
func TestAccTaskGroup_planValidators(t *testing.T) {
	name := testutils.GenerateResourceName()
	notBlank := regexp.MustCompile(`must\s+not\s+be\s+empty\s+or\s+consist\s+only\s+of\s+whitespace`)
	notUUID := regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"project_id"\s+is\s+not\s+a\s+UUID`)
	notTaskUUID := regexp.MustCompile(`"echo"\s+given\s+for\s+"task\[\d+\]\.task_id"\s+is\s+not\s+a\s+UUID`)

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
			`[{ display_name = "Echo Step", task_id = "echo", task_version = "2.*" }]`), notTaskUUID},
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

// checkTaskGroupExtraReadOnlyAttributes compares the read-only attributes added to the task
// group with what the service returns. An attribute the service omits reads back as "", false
// or an empty list; a structured one as the JSON the service sent.
func checkTaskGroupExtraReadOnlyAttributes(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		tg, attrs, err := getTaskGroupFromAPI(s, tfNode)
		if err != nil {
			return err
		}
		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		}
		flag := func(p *bool) string { return strconv.FormatBool(p != nil && *p) }
		doc := func(v interface{}, present bool) (string, error) {
			if !present {
				return "", nil
			}
			b, err := json.Marshal(v)
			return string(b), err
		}
		parent := ""
		if tg.ParentDefinitionId != nil {
			parent = tg.ParentDefinitionId.String()
		}

		want := map[string]string{
			"owner":                      str(tg.Owner),
			"package_location":           str(tg.PackageLocation),
			"package_type":               str(tg.PackageType),
			"parent_definition_id":       parent,
			"preview":                    flag(tg.Preview),
			"release_notes":              str(tg.ReleaseNotes),
			"server_owned":               flag(tg.ServerOwned),
			"show_environment_variables": flag(tg.ShowEnvironmentVariables),
			"source_location":            str(tg.SourceLocation),
		}
		for name, v := range map[string]struct {
			value   interface{}
			present bool
		}{
			"output_variables":   {tg.OutputVariables, tg.OutputVariables != nil},
			"post_job_execution": {tg.PostJobExecution, tg.PostJobExecution != nil},
			"pre_job_execution":  {tg.PreJobExecution, tg.PreJobExecution != nil},
			"restrictions":       {tg.Restrictions, tg.Restrictions != nil},
			"source_definitions": {tg.SourceDefinitions, tg.SourceDefinitions != nil},
		} {
			if want[name], err = doc(v.value, v.present); err != nil {
				return fmt.Errorf("encoding %s: %v", name, err)
			}
		}
		for name, expected := range want {
			if got, ok := attrs[name]; !ok || got != expected {
				return fmt.Errorf("%s: state has %q (set: %t), the service returns %q", name, got, ok, expected)
			}
		}
		for name, list := range map[string]*[]string{"satisfies": tg.Satisfies, "visibility": tg.Visibility} {
			wantCount, wantItems := "0", []string{}
			if list != nil {
				wantCount, wantItems = strconv.Itoa(len(*list)), *list
			}
			if got := attrs[name+".#"]; got != wantCount {
				return fmt.Errorf("%s.#: state has %q, the service returns %q", name, got, wantCount)
			}
			for i, item := range wantItems {
				if got := attrs[name+"."+strconv.Itoa(i)]; got != item {
					return fmt.Errorf("%s.%d: state has %q, the service returns %q", name, i, got, item)
				}
			}
		}
		return nil
	}
}
