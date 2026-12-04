//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

var (
	regexpBuildDefinitionURI    = regexp.MustCompile(`^vstfs:///Build/Definition/[0-9]+$`)
	regexpBuildDefinitionWebURL = regexp.MustCompile(`^https://.+definitionId=[0-9]+`)
)

// TestAccBuildDefinition_Framework_schedulesTagsAndVariableGroups sets schedules, tags and
// variable group links to non-default values, asserts them and the identifiers the service
// reports (uri, type, web_url, yaml_errors), changes every one in place, imports the result and
// finally removes them all.
func TestAccBuildDefinition_Framework_schedulesTagsAndVariableGroups(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	tfNode := "betterado_build_definition.sched"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: hclBuildDefinitionSchedules(name, fixture, 1),
				Check: resource.ComposeTestCheckFunc(
					// build-001: tags.
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(tfNode, "tags.*", "alpha"),
					resource.TestCheckTypeSetElemAttr(tfNode, "tags.*", "beta"),
					// build-024: variable groups.
					resource.TestCheckResourceAttr(tfNode, "variable_groups.#", "1"),
					// build-025..031: the first schedule.
					resource.TestCheckResourceAttr(tfNode, "schedules.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.days_to_build.#", "2"),
					resource.TestCheckTypeSetElemAttr(tfNode, "schedules.0.days_to_build.*", "Mon"),
					resource.TestCheckTypeSetElemAttr(tfNode, "schedules.0.days_to_build.*", "Wed"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.start_hours", "5"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.start_minutes", "30"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.time_zone_id", "Pacific Standard Time"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.schedule_only_with_changes", "false"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.branch_filter.0.include.0", "refs/heads/main"),
					resource.TestCheckResourceAttrSet(tfNode, "schedules.0.schedule_job_id"),
					// The second schedule keeps the defaults.
					resource.TestCheckResourceAttr(tfNode, "schedules.1.days_to_build.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "schedules.1.start_hours", "23"),
					resource.TestCheckResourceAttr(tfNode, "schedules.1.time_zone_id", "UTC"),
					resource.TestCheckResourceAttr(tfNode, "schedules.1.schedule_only_with_changes", "true"),
					resource.TestCheckResourceAttrSet(tfNode, "schedules.1.schedule_job_id"),
					// build-048, -049, -056, -091: what the service reports.
					resource.TestMatchResourceAttr(tfNode, "uri", regexpBuildDefinitionURI),
					resource.TestCheckResourceAttr(tfNode, "type", "build"),
					resource.TestMatchResourceAttr(tfNode, "web_url", regexpBuildDefinitionWebURL),
					resource.TestCheckResourceAttr(tfNode, "yaml_errors.#", "0"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						if got := sortedBuildDefinitionTags(def); strings.Join(got, ",") != "alpha,beta" {
							return fmt.Errorf("service tags = %v, want [alpha beta]", got)
						}
						if def.VariableGroups == nil || len(*def.VariableGroups) != 1 {
							return fmt.Errorf("service variable groups = %v, want one", def.VariableGroups)
						}
						if n := buildDefinitionScheduleCount(def); n != 2 {
							return fmt.Errorf("service schedules = %d, want 2", n)
						}
						return nil
					}),
					captureBuildDefinitionEvidence(tfNode),
				),
			},
			{Config: hclBuildDefinitionSchedules(name, fixture, 1), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclBuildDefinitionSchedules(name, fixture, 2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(tfNode, "tags.*", "gamma"),
					resource.TestCheckResourceAttr(tfNode, "variable_groups.#", "2"),
					resource.TestCheckResourceAttr(tfNode, "schedules.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.days_to_build.#", "3"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.start_hours", "18"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.start_minutes", "45"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.time_zone_id", "UTC"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.schedule_only_with_changes", "true"),
					resource.TestCheckResourceAttr(tfNode, "schedules.0.branch_filter.0.exclude.0", "refs/heads/old"),
					resource.TestCheckResourceAttrSet(tfNode, "schedules.0.schedule_job_id"),
					resource.TestMatchResourceAttr(tfNode, "uri", regexpBuildDefinitionURI),
				),
			},
			{Config: hclBuildDefinitionSchedules(name, fixture, 2), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       testutils.ComputeProjectQualifiedResourceImportID(tfNode),
				ImportStateVerifyIgnore: buildDefinitionImportIgnore,
			},
			// Removing the attributes removes what they set.
			{
				Config: hclBuildDefinitionSchedules(name, fixture, 0),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "tags.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "variable_groups.#", "0"),
					resource.TestCheckResourceAttr(tfNode, "schedules.#", "0"),
					checkBuildDefinitionAPI(tfNode, func(def *build.BuildDefinition) error {
						if got := sortedBuildDefinitionTags(def); len(got) != 0 {
							return fmt.Errorf("service tags = %v, want none", got)
						}
						if def.VariableGroups != nil && len(*def.VariableGroups) != 0 {
							return fmt.Errorf("service variable groups = %v, want none", *def.VariableGroups)
						}
						if n := buildDefinitionScheduleCount(def); n != 0 {
							return fmt.Errorf("service schedules = %d, want 0", n)
						}
						return nil
					}),
				),
			},
			{Config: hclBuildDefinitionSchedules(name, fixture, 0), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// buildDefinitionScheduleCount counts the schedules of every schedule trigger of the definition.
func buildDefinitionScheduleCount(def *build.BuildDefinition) int {
	if def.Triggers == nil {
		return 0
	}
	n := 0
	for _, raw := range *def.Triggers {
		trigger, ok := raw.(map[string]interface{})
		if !ok || trigger["triggerType"] != "schedule" {
			continue
		}
		if list, ok := trigger["schedules"].([]interface{}); ok {
			n += len(list)
		}
	}
	return n
}

func sortedBuildDefinitionTags(def *build.BuildDefinition) []string {
	if def.Tags == nil {
		return nil
	}
	tags := append([]string{}, *def.Tags...)
	sort.Strings(tags)
	return tags
}

// hclBuildDefinitionSchedules renders the definition at one of three stages: 1 (the first
// values), 2 (every value changed) and 0 (none of the attributes set).
func hclBuildDefinitionSchedules(name string, f buildDefinitionFixture, stage int) string {
	groups := fmt.Sprintf(`
resource "betterado_variable_group" "first" {
  project_id   = %[1]q
  name         = "%[2]s-one"
  allow_access = true
  variable = [{
    name  = "key1"
    value = "value1"
  }]
}

resource "betterado_variable_group" "second" {
  project_id   = %[1]q
  name         = "%[2]s-two"
  allow_access = true
  variable = [{
    name  = "key2"
    value = "value2"
  }]
}
`, f.ProjectID, name)

	var extra string
	switch stage {
	case 1:
		extra = `
  tags            = ["alpha", "beta"]
  variable_groups = [betterado_variable_group.first.id]

  schedules {
    days_to_build              = ["Mon", "Wed"]
    start_hours                = 5
    start_minutes              = 30
    time_zone_id               = "Pacific Standard Time"
    schedule_only_with_changes = false
    branch_filter {
      include = ["refs/heads/main"]
    }
  }

  schedules {
    days_to_build = ["Sun"]
    start_hours   = 23
    branch_filter {
      include = ["refs/heads/main"]
    }
  }
`
	case 2:
		extra = `
  tags            = ["alpha", "gamma"]
  variable_groups = [betterado_variable_group.first.id, betterado_variable_group.second.id]

  schedules {
    days_to_build = ["Tue", "Thu", "Sat"]
    start_hours   = 18
    start_minutes = 45
    branch_filter {
      include = ["refs/heads/main"]
      exclude = ["refs/heads/old"]
    }
  }
`
	}
	return groups + fmt.Sprintf(`
resource "betterado_build_definition" "sched" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
    yml_path    = "azure-pipelines.yml"
  }
%[4]s
}
`, f.ProjectID, name, f.RepoID, extra)
}
