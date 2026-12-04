//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// bddsAccCheckRetentionAgainstAPI compares the retention rules the data source reports with the
// ones the service holds for the definition, whatever their number (the service keeps rules for
// classic pipelines only, and may hold defaults for others).
func bddsAccCheckRetentionAgainstAPI(ds string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[ds]
		if !ok {
			return fmt.Errorf("data source %s not found in state", ds)
		}
		var rules []build.RetentionPolicy
		if err := checkBuildDefinitionAPI(ds, func(def *build.BuildDefinition) error {
			if def.RetentionRules != nil {
				rules = *def.RetentionRules
			}
			return nil
		})(s); err != nil {
			return err
		}
		attrs := rs.Primary.Attributes
		if got := attrs["retention_rule.#"]; got != strconv.Itoa(len(rules)) {
			return fmt.Errorf("data source retention_rule.# = %q, service holds %d", got, len(rules))
		}
		for i, rule := range rules {
			if rule.DaysToKeep != nil {
				if got, want := attrs[fmt.Sprintf("retention_rule.%d.days_to_keep", i)], strconv.Itoa(*rule.DaysToKeep); got != want {
					return fmt.Errorf("retention_rule.%d.days_to_keep = %q, service holds %q", i, got, want)
				}
			}
			if rule.MinimumToKeep != nil {
				if got, want := attrs[fmt.Sprintf("retention_rule.%d.minimum_to_keep", i)], strconv.Itoa(*rule.MinimumToKeep); got != want {
					return fmt.Errorf("retention_rule.%d.minimum_to_keep = %q, service holds %q", i, got, want)
				}
			}
		}
		return nil
	}
}

// TestAccBuildDefinition_Framework_DataSourceReferences reads the tags, the variable groups and
// the identifiers the service reports (uri, type, web_url, quality, queue_id, yaml_errors) through
// the data source, by definition ID and by name, and follows an update and the removal of the
// tags and the variable groups.
func TestAccBuildDefinition_Framework_DataSourceReferences(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	res := "betterado_build_definition.sched"
	byID := "data.betterado_build_definition.by_id"
	byName := "data.betterado_build_definition.by_name"

	config := func(stage int) string {
		return hclBuildDefinitionSchedules(name, fixture, stage) + bddsAccFieldsDataSources(fixture.ProjectID, "sched")
	}
	pairs := []string{"uri", "type", "web_url", "quality", "queue_id", "yaml_errors.#", "tags.#", "variable_groups.#"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: config(1),
				Check: resource.ComposeTestCheckFunc(append(
					append(
						bddsAccFieldPairs(byID, res, pairs...),
						bddsAccFieldPairs(byName, res, pairs...)...,
					),
					// build-108: tags.
					resource.TestCheckResourceAttr(byID, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(byID, "tags.*", "alpha"),
					resource.TestCheckTypeSetElemAttr(byID, "tags.*", "beta"),
					// build-131: variable groups.
					resource.TestCheckResourceAttr(byID, "variable_groups.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(byID, "variable_groups.*", "betterado_variable_group.first", "id"),
					// build-149, -150, -151, -154, -157, -163: what the service reports.
					resource.TestMatchResourceAttr(byID, "uri", regexpBuildDefinitionURI),
					resource.TestCheckResourceAttr(byID, "type", "build"),
					resource.TestCheckResourceAttr(byID, "quality", "definition"),
					resource.TestCheckResourceAttrSet(byID, "queue_id"),
					resource.TestMatchResourceAttr(byID, "web_url", regexpBuildDefinitionWebURL),
					resource.TestCheckResourceAttr(byID, "yaml_errors.#", "0"),
					checkBuildDefinitionAPI(byID, func(def *build.BuildDefinition) error {
						if def.Uri == nil || def.Queue == nil || def.Queue.Id == nil {
							return fmt.Errorf("service reported uri %v and queue %v", def.Uri, def.Queue)
						}
						return nil
					}),
					captureBuildDefinitionFrameworkDSEvidence(byID),
				)...),
			},
			{Config: config(1), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config(2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "tags.#", "2"),
					resource.TestCheckTypeSetElemAttr(byID, "tags.*", "gamma"),
					resource.TestCheckResourceAttr(byName, "variable_groups.#", "2"),
					resource.TestCheckTypeSetElemAttrPair(byName, "variable_groups.*", "betterado_variable_group.second", "id"),
				),
			},
			{Config: config(2), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config(0),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "tags.#", "0"),
					resource.TestCheckResourceAttr(byID, "variable_groups.#", "0"),
				),
			},
			{Config: config(0), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// bddsAccHCLCheckoutProperties renders a definition with non-default checkout options, repository
// properties and definition properties; the updated form changes every one of them.
func bddsAccHCLCheckoutProperties(name string, f buildDefinitionFixture, updated bool) string {
	submodules, clean, root, repoProps, props := true, "true", "$/acc", `{ fetchDepth = "3", gitLfsSupport = "true" }`, `{ owner = "platform" }`
	if updated {
		submodules, clean, root, repoProps, props = false, "false", "$/acc2", `{ fetchDepth = "5" }`, `{ owner = "security", tier = "1" }`
	}
	return fmt.Sprintf(`
resource "betterado_build_definition" "checkout" {
  project_id = %[1]q
  name       = %[2]q

  repository {
    repo_type           = "TfsGit"
    repo_id             = %[3]q
    branch_name         = "refs/heads/main"
    yml_path            = "azure-pipelines.yml"
    checkout_submodules = %[4]t
    clean               = %[5]q
    root_folder         = %[6]q
    properties          = %[7]s
  }

  properties = %[8]s
}
`, f.ProjectID, name, f.RepoID, submodules, clean, root, repoProps, props)
}

// TestAccBuildDefinition_Framework_DataSourceCheckoutAndProperties reads the repository checkout
// options and properties, the definition's property bag and the retention rules through the data
// source, by definition ID and by name, and follows an update of them.
func TestAccBuildDefinition_Framework_DataSourceCheckoutAndProperties(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	res := "betterado_build_definition.checkout"
	byID := "data.betterado_build_definition.by_id"
	byName := "data.betterado_build_definition.by_name"

	config := func(updated bool) string {
		return bddsAccHCLCheckoutProperties(name, fixture, updated) + bddsAccFieldsDataSources(fixture.ProjectID, "checkout")
	}
	pairs := []string{
		"repository.0.checkout_submodules", "repository.0.clean", "repository.0.root_folder",
		"repository.0.properties.fetchDepth", "properties.owner",
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: config(false),
				Check: resource.ComposeTestCheckFunc(append(
					append(
						bddsAccFieldPairs(byID, res, pairs...),
						bddsAccFieldPairs(byName, res, pairs...)...,
					),
					// build-143..146: the checkout options and the repository properties.
					resource.TestCheckResourceAttr(byID, "repository.0.checkout_submodules", "true"),
					resource.TestCheckResourceAttr(byID, "repository.0.clean", "true"),
					resource.TestCheckResourceAttr(byID, "repository.0.root_folder", "$/acc"),
					resource.TestCheckResourceAttr(byID, "repository.0.properties.fetchDepth", "3"),
					resource.TestCheckResourceAttr(byID, "repository.0.properties.gitLfsSupport", "true"),
					resource.TestCheckNoResourceAttr(byID, "repository.0.properties.reportBuildStatus"),
					// build-117: the property bag.
					resource.TestCheckResourceAttr(byID, "properties.owner", "platform"),
					resource.TestCheckResourceAttr(byName, "properties.owner", "platform"),
					// build-118..124: whatever retention rules the service holds.
					bddsAccCheckRetentionAgainstAPI(byID),
					bddsAccCheckRetentionAgainstAPI(byName),
					captureBuildDefinitionFrameworkDSEvidence(byID),
				)...),
			},
			{Config: config(false), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "repository.0.checkout_submodules", "false"),
					resource.TestCheckResourceAttr(byID, "repository.0.clean", "false"),
					resource.TestCheckResourceAttr(byID, "repository.0.root_folder", "$/acc2"),
					resource.TestCheckResourceAttr(byID, "repository.0.properties.fetchDepth", "5"),
					resource.TestCheckNoResourceAttr(byID, "repository.0.properties.gitLfsSupport"),
					resource.TestCheckResourceAttr(byID, "properties.owner", "security"),
					resource.TestCheckResourceAttr(byName, "properties.tier", "1"),
				),
			},
			{Config: config(true), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccBuildDefinition_Framework_DataSourceRetentionRules reads the retention rules of a classic
// designer pipeline through the data source. It skips when the organisation does not allow
// classic build pipelines.
func TestAccBuildDefinition_Framework_DataSourceRetentionRules(t *testing.T) {
	skipUnlessClassicPipelinesAllowed(t)
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	byID := "data.betterado_build_definition.by_id"
	byName := "data.betterado_build_definition.by_name"

	config := func(days int, branch string, deleteRecord bool) string {
		return fmt.Sprintf(`
resource "betterado_build_definition" "retention" {
  project_id   = %[1]q
  name         = %[2]q
  process_type = 1

  repository {
    repo_type   = "TfsGit"
    repo_id     = %[3]q
    branch_name = "refs/heads/main"
  }

  jobs {
    name     = "Build"
    ref_name = "Job_1"

    target {
      type = "AgentJob"
    }

    steps {
      display_name      = "Say hello"
      task_id           = %[7]q
      task_version_spec = "2.*"
      inputs            = { script = "echo hello" }
    }
  }

  retention_rule {
    branches                 = ["+refs/heads/%[5]s"]
    artifacts                = ["drop"]
    artifact_types_to_delete = ["FilePath"]
    days_to_keep             = %[4]d
    minimum_to_keep          = 2
    delete_build_record      = %[6]t
    delete_test_results      = false
  }
}
`, fixture.ProjectID, name, fixture.RepoID, days, branch, deleteRecord, cmdLineTaskID) +
			bddsAccFieldsDataSources(fixture.ProjectID, "retention")
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: config(7, "main", false),
				Check: resource.ComposeTestCheckFunc(
					// build-118..124: every attribute of the rule.
					resource.TestCheckResourceAttr(byID, "retention_rule.#", "1"),
					resource.TestCheckResourceAttr(byID, "retention_rule.0.branches.0", "+refs/heads/main"),
					resource.TestCheckResourceAttr(byID, "retention_rule.0.artifacts.0", "drop"),
					resource.TestCheckResourceAttr(byID, "retention_rule.0.artifact_types_to_delete.0", "FilePath"),
					resource.TestCheckResourceAttr(byID, "retention_rule.0.days_to_keep", "7"),
					resource.TestCheckResourceAttr(byID, "retention_rule.0.minimum_to_keep", "2"),
					resource.TestCheckResourceAttr(byID, "retention_rule.0.delete_build_record", "false"),
					resource.TestCheckResourceAttr(byID, "retention_rule.0.delete_test_results", "false"),
					bddsAccCheckRetentionAgainstAPI(byID),
					bddsAccCheckRetentionAgainstAPI(byName),
				),
			},
			{Config: config(7, "main", false), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config(14, "release", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "retention_rule.0.branches.0", "+refs/heads/release"),
					resource.TestCheckResourceAttr(byID, "retention_rule.0.days_to_keep", "14"),
					resource.TestCheckResourceAttr(byName, "retention_rule.0.delete_build_record", "true"),
				),
			},
			{Config: config(14, "release", true), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
