//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// bddsAccFieldsDataSources reads the definition `resName` through the data source twice: by its
// definition ID and by its name. depends_on defers the reads to apply time, so an update step
// reports the updated definition.
func bddsAccFieldsDataSources(projectID, resName string) string {
	return fmt.Sprintf(`
data "betterado_build_definition" "by_id" {
  project_id    = %[1]q
  definition_id = tonumber(betterado_build_definition.%[2]s.id)
  depends_on    = [betterado_build_definition.%[2]s]
}

data "betterado_build_definition" "by_name" {
  project_id = %[1]q
  name       = betterado_build_definition.%[2]s.name
  depends_on = [betterado_build_definition.%[2]s]
}
`, projectID, resName)
}

// bddsAccFieldPairs asserts that the data source reports the resource's value for each attribute.
func bddsAccFieldPairs(ds, res string, attrs ...string) []resource.TestCheckFunc {
	checks := make([]resource.TestCheckFunc, 0, len(attrs))
	for _, a := range attrs {
		checks = append(checks, resource.TestCheckResourceAttrPair(ds, a, res, a))
	}
	return checks
}

// bddsAccCheckDropLocation compares the data source's drop_location with the service's own value:
// Azure DevOps does not echo it for YAML pipelines, in which case the attribute is absent.
func bddsAccCheckDropLocation(ds string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[ds]
		if !ok {
			return fmt.Errorf("data source %s not found in state", ds)
		}
		want := ""
		if err := checkBuildDefinitionAPI(ds, func(def *build.BuildDefinition) error {
			if def.DropLocation != nil {
				want = *def.DropLocation
			}
			return nil
		})(s); err != nil {
			return err
		}
		if got := rs.Primary.Attributes["drop_location"]; got != want {
			return fmt.Errorf("data source drop_location = %q, service reports %q", got, want)
		}
		return nil
	}
}

// TestAccBuildDefinition_Framework_DataSourceDefinitionFields reads a definition that sets every
// scalar field and a build completion trigger, by definition ID and by name, and follows an update
// of those fields. The data source must report what the resource wrote and what the service holds.
func TestAccBuildDefinition_Framework_DataSourceDefinitionFields(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	res := "betterado_build_definition.complete"
	upstream := "betterado_build_definition.upstream"
	byID := "data.betterado_build_definition.by_id"
	byName := "data.betterado_build_definition.by_name"

	create := hclBuildDefinitionComplete(name, fixture, buildDefinitionCompleteCreate) + bddsAccFieldsDataSources(fixture.ProjectID, "complete")
	update := hclBuildDefinitionComplete(name, fixture, buildDefinitionCompleteUpdate) + bddsAccFieldsDataSources(fixture.ProjectID, "complete")

	scalarAttrs := []string{
		"id", "name", "revision", "description", "comment", "build_number_format", "badge_enabled",
		"job_timeout_in_minutes", "job_cancel_timeout_in_minutes", "demands.#", "agent_pool_id",
		"agent_pool_is_hosted", "authored_by.id", "authored_by.display_name", "authored_by.unique_name",
		"created_date", "drafts.#", "queue_status",
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: create,
				Check: resource.ComposeTestCheckFunc(append(
					append(
						// build-106: the lookup by definition ID finds the definition the name lookup finds.
						bddsAccFieldPairs(byID, res, scalarAttrs...),
						bddsAccFieldPairs(byName, res, scalarAttrs...)...,
					),
					resource.TestCheckResourceAttrPair(byID, "definition_id", res, "id"),
					resource.TestCheckResourceAttrPair(byName, "definition_id", res, "id"),
					// build-109, -110, -111, -112, -113, -114, -115: the fields the resource set.
					resource.TestCheckResourceAttr(byID, "description", "acceptance description"),
					resource.TestCheckResourceAttr(byID, "build_number_format", "$(Date:yyyyMMdd)-acc$(Rev:.r)"),
					resource.TestCheckResourceAttr(byID, "badge_enabled", "true"),
					resource.TestCheckResourceAttr(byID, "job_timeout_in_minutes", "45"),
					resource.TestCheckResourceAttr(byID, "job_cancel_timeout_in_minutes", "10"),
					resource.TestCheckResourceAttr(byID, "comment", "acceptance revision comment"),
					resource.TestCheckResourceAttr(byID, "demands.#", "1"),
					resource.TestCheckResourceAttr(byID, "demands.0", "npm"),
					// build-116: drop_location, whatever the service echoes.
					bddsAccCheckDropLocation(byID),
					// build-147, -148, -155, -156: what the service reports about the definition.
					resource.TestCheckResourceAttrSet(byID, "created_date"),
					resource.TestCheckResourceAttrSet(byID, "authored_by.id"),
					resource.TestCheckResourceAttrSet(byID, "agent_pool_id"),
					resource.TestCheckResourceAttr(byID, "agent_pool_is_hosted", "true"),
					// build-152, -153: a definition that is not a draft has none.
					resource.TestCheckNoResourceAttr(byID, "draft_of.id"),
					resource.TestCheckResourceAttr(byID, "drafts.#", "0"),
					// build-139, -140, -141: the build completion trigger.
					resource.TestCheckResourceAttr(byID, "build_completion_trigger.#", "1"),
					resource.TestCheckResourceAttrPair(byID, "build_completion_trigger.0.definition_id", upstream, "id"),
					resource.TestCheckResourceAttr(byID, "build_completion_trigger.0.requires_successful_build", "false"),
					resource.TestCheckResourceAttr(byID, "build_completion_trigger.0.branch_filter.0.include.0", "refs/heads/main"),
					resource.TestCheckResourceAttr(byID, "ci_trigger.0.override.0.max_concurrent_builds_per_branch", "2"),
					checkBuildDefinitionAPI(byID, func(def *build.BuildDefinition) error {
						if def.Comment == nil || *def.Comment != "acceptance revision comment" {
							return fmt.Errorf("service comment = %v", def.Comment)
						}
						return nil
					}),
					captureBuildDefinitionFrameworkDSEvidence(byID),
				)...),
			},
			{Config: create, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: update,
				Check: resource.ComposeTestCheckFunc(append(
					append(
						bddsAccFieldPairs(byID, res, scalarAttrs...),
						bddsAccFieldPairs(byName, res, scalarAttrs...)...,
					),
					resource.TestCheckResourceAttr(byID, "description", "updated description"),
					resource.TestCheckResourceAttr(byID, "comment", "updated revision comment"),
					resource.TestCheckResourceAttr(byID, "build_number_format", "$(Date:yyyyMMdd)-upd$(Rev:.r)"),
					resource.TestCheckResourceAttr(byID, "badge_enabled", "false"),
					resource.TestCheckResourceAttr(byID, "job_timeout_in_minutes", "60"),
					resource.TestCheckResourceAttr(byID, "job_cancel_timeout_in_minutes", "15"),
					resource.TestCheckResourceAttr(byID, "demands.#", "2"),
					resource.TestCheckResourceAttr(byID, "queue_status", "paused"),
					resource.TestCheckResourceAttr(byID, "build_completion_trigger.#", "0"),
				)...),
			},
			{Config: update, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccBuildDefinition_Framework_DataSourceSchedules reads the schedules of a definition through
// the data source, by definition ID, and follows an update of them.
func TestAccBuildDefinition_Framework_DataSourceSchedules(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	res := "betterado_build_definition.sched"
	byID := "data.betterado_build_definition.by_id"
	byName := "data.betterado_build_definition.by_name"

	create := hclBuildDefinitionSchedules(name, fixture, 1) + bddsAccFieldsDataSources(fixture.ProjectID, "sched")
	update := hclBuildDefinitionSchedules(name, fixture, 2) + bddsAccFieldsDataSources(fixture.ProjectID, "sched")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: create,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "schedules.#", "2"),
					resource.TestCheckResourceAttr(byName, "schedules.#", "2"),
					resource.TestCheckResourceAttr(byID, "schedules.0.days_to_build.#", "2"),
					resource.TestCheckTypeSetElemAttr(byID, "schedules.0.days_to_build.*", "Mon"),
					resource.TestCheckTypeSetElemAttr(byID, "schedules.0.days_to_build.*", "Wed"),
					resource.TestCheckResourceAttr(byID, "schedules.0.start_hours", "5"),
					resource.TestCheckResourceAttr(byID, "schedules.0.start_minutes", "30"),
					resource.TestCheckResourceAttr(byID, "schedules.0.time_zone_id", "Pacific Standard Time"),
					resource.TestCheckResourceAttr(byID, "schedules.0.schedule_only_with_changes", "false"),
					resource.TestCheckResourceAttr(byID, "schedules.0.branch_filter.0.include.0", "refs/heads/main"),
					resource.TestCheckResourceAttrPair(byID, "schedules.0.schedule_job_id", res, "schedules.0.schedule_job_id"),
					resource.TestCheckResourceAttr(byID, "schedules.1.days_to_build.#", "1"),
					resource.TestCheckTypeSetElemAttr(byID, "schedules.1.days_to_build.*", "Sun"),
					resource.TestCheckResourceAttr(byID, "schedules.1.start_hours", "23"),
					resource.TestCheckResourceAttr(byID, "schedules.1.time_zone_id", "UTC"),
					resource.TestCheckResourceAttr(byID, "schedules.1.schedule_only_with_changes", "true"),
					resource.TestCheckResourceAttrSet(byID, "schedules.1.schedule_job_id"),
					checkBuildDefinitionAPI(byID, func(def *build.BuildDefinition) error {
						if n := buildDefinitionScheduleCount(def); n != 2 {
							return fmt.Errorf("service schedules = %d, want 2", n)
						}
						return nil
					}),
					captureBuildDefinitionFrameworkDSEvidence(byID),
				),
			},
			{Config: create, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "schedules.#", "1"),
					resource.TestCheckResourceAttr(byID, "schedules.0.days_to_build.#", "3"),
					resource.TestCheckResourceAttr(byID, "schedules.0.start_hours", "18"),
					resource.TestCheckResourceAttr(byID, "schedules.0.start_minutes", "45"),
					resource.TestCheckResourceAttr(byID, "schedules.0.branch_filter.0.exclude.0", "refs/heads/old"),
					resource.TestCheckResourceAttrPair(byID, "schedules.0.schedule_job_id", res, "schedules.0.schedule_job_id"),
				),
			},
			{Config: update, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
