//go:build all || resource_build_definition_framework

package build

import (
	"context"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

// buildDefinitionUpgradeAPI is the definition the service holds for the 2.0.2 configuration
// below: one plain variable, one secret variable (whose value the service never returns).
func buildDefinitionUpgradeAPI() *build.BuildDefinition {
	def := apiDefinition()
	def.Id = converter.Int(3456)
	def.Name = converter.String("upgraded-build")
	def.Path = converter.String(`\upgraded-folder`)
	def.Revision = converter.Int(1)
	def.Process = map[string]interface{}{"type": float64(2), "yamlFilename": ""}
	def.Uri = converter.String("vstfs:///Build/Definition/3456")
	quality, kind := build.DefinitionQualityValues.Definition, build.DefinitionTypeValues.Build
	def.Quality, def.Type = &quality, &kind
	def.Links = map[string]interface{}{"web": map[string]interface{}{"href": "https://x/_build/definition?definitionId=3456"}}
	def.Repository.DefaultBranch = converter.String("refs/heads/feature")
	def.Variables = &map[string]build.BuildDefinitionVariable{
		"PLAIN":  {Value: converter.String("one"), IsSecret: converter.Bool(false), AllowOverride: converter.Bool(true)},
		"HIDDEN": {IsSecret: converter.Bool(true), AllowOverride: converter.Bool(true)},
	}
	def.Triggers = &[]interface{}{map[string]interface{}{
		"triggerType":                  "continuousIntegration",
		"settingsSourceType":           float64(1),
		"batchChanges":                 true,
		"maxConcurrentBuildsPerBranch": float64(1),
		"branchFilters":                []interface{}{"+main", "-old/*"},
		"pathFilters":                  []interface{}{"-docs/*"},
		"pollingJobId":                 "",
	}}
	return def
}

// buildDefinitionUpgradeCase is the rehearsal's build definition: the state 2.0.2 wrote for it
// (every attribute of a `variable` filled in, defaults included) and the configuration that made
// it, which names only what it means.
func buildDefinitionUpgradeCase(t *testing.T) upgradetest.Case {
	t.Helper()
	buildMock := azdosdkmocks.NewMockBuildClient(gomock.NewController(t))
	buildMock.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ build.GetDefinitionArgs) (*build.BuildDefinition, error) {
			return buildDefinitionUpgradeAPI(), nil
		}).AnyTimes()

	repository := map[string]any{
		"repo_type": "TfsGit", "repo_id": "repo-guid", "branch_name": "refs/heads/feature",
	}
	ciTrigger := []any{map[string]any{
		"use_yaml": false,
		"override": []any{map[string]any{
			"batch":         true,
			"branch_filter": []any{map[string]any{"include": []any{"main"}, "exclude": []any{"old/*"}}},
			"path_filter":   []any{map[string]any{"exclude": []any{"docs/*"}}},
		}},
	}}
	config := map[string]any{
		"project_id": "proj-guid",
		"name":       "upgraded-build",
		"path":       `\upgraded-folder`,
		"repository": []any{repository},
		"ci_trigger": ciTrigger,
		"variable": []any{
			map[string]any{"name": "PLAIN", "value": "one", "allow_override": true},
			map[string]any{"name": "HIDDEN", "is_secret": true, "secret_value": "made-up-secret-1"},
		},
	}
	state := map[string]any{
		"id":                      "3456",
		"project_id":              "proj-guid",
		"name":                    "upgraded-build",
		"path":                    `\upgraded-folder`,
		"revision":                1,
		"job_authorization_scope": "projectCollection",
		"queue_status":            "enabled",
		"skip_first_run":          true,
		"agent_pool_name":         "Azure Pipelines",
		"repository": []any{map[string]any{
			"repo_type": "TfsGit", "repo_id": "repo-guid", "branch_name": "refs/heads/feature",
			"github_enterprise_url": "", "report_build_status": true, "service_connection_id": "",
			"url": "https://x/_git/friendly-repo", "yml_path": "",
		}},
		"ci_trigger": []any{map[string]any{
			"use_yaml": false,
			"override": []any{map[string]any{
				"batch":                            true,
				"max_concurrent_builds_per_branch": 1,
				"polling_job_id":                   "",
				"branch_filter":                    []any{map[string]any{"include": []any{"main"}, "exclude": []any{"old/*"}}},
				"path_filter":                      []any{map[string]any{"exclude": []any{"docs/*"}}},
			}},
		}},
		"variable": []any{
			map[string]any{"name": "PLAIN", "value": "one", "secret_value": "", "is_secret": false, "allow_override": true},
			map[string]any{"name": "HIDDEN", "value": "", "secret_value": "made-up-secret-1", "is_secret": true, "allow_override": true},
		},
	}
	return upgradetest.Case{
		NewResource: NewBuildDefinitionResource,
		Client:      &client.AggregatedClient{BuildClient: buildMock, Ctx: context.Background()},
		State:       state,
		Config:      config,
	}
}

// The state 2.0.2 wrote for a variable spells out every default; the configuration does not. The
// first plan shows the variable set changed, but applying it writes nothing to the service (the
// mock has no UpdateDefinition: a call would fail the test) and the plan after it is empty.
func TestBuildDefinitionUpgrade_variableSpellingSettlesWithoutAWrite(t *testing.T) {
	first, second := upgradetest.Settles(t, buildDefinitionUpgradeCase(t))
	assert.Contains(t, topLevelDiffs(first.Diffs), "variable")
	for _, kept := range []string{"quality", "type", "uri", "web_url", "latest_build", "latest_completed_build", "draft_of", "name", "path", "repository", "ci_trigger"} {
		assert.NotContains(t, topLevelDiffs(first.Diffs), kept, "%s must not show as changed or unknown:\n%s", kept, first)
	}
	assert.Empty(t, first.RequiresReplace)
	assert.True(t, second.Empty(), "the plan after the apply must be empty:\n%s", second)
}

// A second plan of a definition this release wrote itself is empty at once.
func TestBuildDefinitionUpgrade_variablesFoldedBackPlanNothing(t *testing.T) {
	c := buildDefinitionUpgradeCase(t)
	c.State["variable"] = []any{
		map[string]any{"name": "PLAIN", "value": "one", "allow_override": true},
		map[string]any{"name": "HIDDEN", "is_secret": true, "secret_value": "made-up-secret-1"},
	}
	upgradetest.AssertEmptyPlan(t, c)
}

// A definition this release creates, with the same variables, plans nothing afterwards.
func TestBuildDefinitionUpgrade_createdDefinitionPlansNothing(t *testing.T) {
	c := buildDefinitionUpgradeCase(t)
	buildMock := azdosdkmocks.NewMockBuildClient(gomock.NewController(t))
	buildMock.EXPECT().CreateDefinition(gomock.Any(), gomock.Any()).Return(buildDefinitionUpgradeAPI(), nil)
	buildMock.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).Return(buildDefinitionUpgradeAPI(), nil).AnyTimes()
	c.Client = &client.AggregatedClient{BuildClient: buildMock, Ctx: context.Background()}
	upgradetest.AssertCreateSettles(t, c)
}

// Changing what a variable means is a write.
func TestBuildDefinitionUpgrade_changedVariableValueIsStillAnUpdate(t *testing.T) {
	c := buildDefinitionUpgradeCase(t)
	c.Config["variable"] = []any{
		map[string]any{"name": "PLAIN", "value": "two", "allow_override": true},
		map[string]any{"name": "HIDDEN", "is_secret": true, "secret_value": "made-up-secret-1"},
	}
	r := upgradetest.Run(t, c)
	assert.Contains(t, topLevelDiffs(r.Diffs), "variable")
	assert.False(t, bdFwOnlyVariableSpellingChanged(r.Planned, r.Refreshed), "a changed value must be written to the service")
}

// topLevelDiffs keeps the top-level attribute of each diff once.
func topLevelDiffs(diffs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, d := range diffs {
		name := strings.FieldsFunc(d, func(r rune) bool { return r == '.' || r == '[' })[0]
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}
