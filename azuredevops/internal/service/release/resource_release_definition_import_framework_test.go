//go:build all || resource_release_definition

package release

import (
	"strings"
	"testing"

	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
)

// TestReleaseDefinitionImport_projectNameIsResolved: an import by project name stores the project's ID, so a
// configuration with the ID does not plan a replacement.
func TestReleaseDefinitionImport_projectNameIsResolved(t *testing.T) {
	_, s := newReleaseDefinitionLifecycle(t)
	require.Empty(t, s.Import("Fabrikam/12").Errors)
	assert.Equal(t, releaseDefinitionLifecycleProjectID, s.StateString("project_id"))
	plan := s.Plan(releaseDefinitionLifecycleConfig())
	assert.True(t, plan.Empty(), "%s", plan)
}

func TestReleaseDefinitionImport_rejectsWhatItCannotResolve(t *testing.T) {
	for id, want := range map[string]string{
		"Nowhere/12": `project "Nowhere"`,
		"12":         "Expected format",
		"/12":        "Expected format",
		"Fabrikam/":  "Expected format",
		releaseDefinitionLifecycleProjectID + "/app-release": "app-release",
	} {
		t.Run(id, func(t *testing.T) {
			f, s := newReleaseDefinitionLifecycle(t)
			res := s.Import(id)
			require.Len(t, res.Errors, 1)
			assert.Contains(t, res.Errors[0], want)
			assert.Zero(t, f.gets, "nothing is read for an import ID that is refused")
		})
	}
}

// TestReleaseDefinitionImport_projectIDIsCanonical: every form of a UUID is stored in the form the service writes.
func TestReleaseDefinitionImport_projectIDIsCanonical(t *testing.T) {
	const canonical = "abcdef12-3456-7890-abcd-ef1234567890"
	for _, form := range []string{
		canonical, strings.ToUpper(canonical), "{" + canonical + "}", strings.ReplaceAll(canonical, "-", ""), "urn:uuid:" + canonical,
	} {
		_, s := newReleaseDefinitionLifecycle(t)
		require.Empty(t, s.Import(form+"/12").Errors, form)
		assert.Equal(t, canonical, s.StateString("project_id"), form)
	}
}

func releaseDefinitionLifecycleProject(value any) func(config, stage, artifact map[string]any) {
	return func(config, _, _ map[string]any) { config["project_id"] = value }
}

// TestReleaseDefinitionProject_nameAndIDAreOneProject: project_id written in another way than the state has it is not
// another project. Applying it changes the state and saves nothing.
func TestReleaseDefinitionProject_nameAndIDAreOneProject(t *testing.T) {
	for name, tc := range map[string]struct {
		config  string
		lookups int
	}{
		"name":            {"Fabrikam", 1},
		"upper-case UUID": {"{" + releaseDefinitionLifecycleProjectID + "}", 0},
	} {
		t.Run(name, func(t *testing.T) {
			f, s := releaseDefinitionLifecycleImported(t)
			config := releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleProject(tc.config))
			plan := s.Plan(config)
			require.Empty(t, plan.Errors)
			assert.Empty(t, plan.RequiresReplace)
			assert.Equal(t, []string{"project_id"}, plan.Diffs)
			assert.Empty(t, plan.Warnings, "nothing is saved")
			assert.Equal(t, tc.lookups, f.lookups)
			require.Empty(t, s.Apply().Errors)
			assert.Empty(t, f.sent)

			// The state now has the configured value: an empty plan, without a lookup.
			lookups := f.lookups
			settled := s.Plan(config)
			assert.True(t, settled.Empty(), "%s", settled)
			assert.Equal(t, lookups, f.lookups)

			// And back to the ID.
			back := s.Plan(releaseDefinitionLifecycleConfig())
			assert.Empty(t, back.Errors)
			assert.Empty(t, back.RequiresReplace)
		})
	}
	t.Run("with another change", func(t *testing.T) {
		f, s := releaseDefinitionLifecycleImported(t)
		plan := s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleProject("Fabrikam"), releaseDefinitionLifecycleDescribe("changed")))
		require.Empty(t, plan.Errors)
		assert.Empty(t, plan.RequiresReplace)
		require.Empty(t, s.Apply().Errors)
		assert.Equal(t, "changed", *f.stored.Description)
		assert.Equal(t, "Fabrikam", s.StateString("project_id"))
	})
}

// TestReleaseDefinitionProject_anotherProjectReplaces: a different project still replaces, also one that does not exist
// yet; a lookup that fails stops the plan, as a replacement cannot be undone.
func TestReleaseDefinitionProject_anotherProjectReplaces(t *testing.T) {
	for _, project := range []any{"Contoso", "Nowhere", "22222222-2222-2222-2222-222222222222"} {
		_, s := releaseDefinitionLifecycleImported(t)
		plan := s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleProject(project)))
		require.Empty(t, plan.Errors)
		assert.Equal(t, []string{"project_id"}, plan.RequiresReplace, "%v", project)
	}
	f, s := releaseDefinitionLifecycleImported(t)
	f.lookupErr = assert.AnError
	plan := s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleProject("Fabrikam")))
	require.Len(t, plan.Errors, 1)
	assert.Contains(t, plan.Errors[0], "Fabrikam")
}

// TestReleaseDefinitionProject_unknownWhenPlanning: a project_id that is not known yet (from a data source that waits for
// another resource) never replaces the definition. Alone it plans nothing; with another change, in the configuration or
// in the portal, it plans an update, which is saved in place once the project turns out to be the same.
func TestReleaseDefinitionProject_unknownWhenPlanning(t *testing.T) {
	unknown := releaseDefinitionLifecycleProject(upgradetest.Unknown)
	t.Run("nothing else", func(t *testing.T) {
		_, s := releaseDefinitionLifecycleImported(t)
		plan := s.Plan(releaseDefinitionLifecycleConfig(unknown))
		assert.True(t, plan.Empty(), "%s", plan)
		assert.Empty(t, plan.Warnings)
	})
	portalEdit := func(f *releaseDefinitionLifecycleFake) {
		f.edit(func(def *releaseapi.ReleaseDefinition) {
			(*def.Variables)["APP_ENV"] = releaseapi.ConfigurationVariableValue{Value: converter.String("staging")}
		})
	}
	same := func(_, _, _ map[string]any) {}
	for name, tc := range map[string]struct {
		edit   func(f *releaseDefinitionLifecycleFake)
		change func(config, stage, artifact map[string]any)
	}{
		"a change in the configuration": {func(*releaseDefinitionLifecycleFake) {}, releaseDefinitionLifecycleDescribe("changed")},
		"an edit in the portal":         {portalEdit, same},
	} {
		for _, project := range []string{releaseDefinitionLifecycleProjectID, "Fabrikam"} {
			t.Run(name+", project "+project, func(t *testing.T) {
				f, s := releaseDefinitionLifecycleImported(t)
				tc.edit(f)
				plan := s.Plan(releaseDefinitionLifecycleConfig(unknown, tc.change))
				require.Empty(t, plan.Errors)
				assert.Empty(t, plan.RequiresReplace)
				assert.False(t, plan.Empty())
				require.Len(t, plan.Warnings, 1)
				assert.NotContains(t, plan.Warnings[0], "are lost")

				config := releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleProject(project), tc.change)
				final := s.Resolve(config)
				require.Empty(t, final.Errors)
				assert.Empty(t, final.RequiresReplace)
				require.Empty(t, s.Apply().Errors)
				require.Len(t, f.sent, 1)
				assert.Equal(t, "REAL", *(*f.stored.Variables)["SIGNING_KEY"].Value)
				assert.Equal(t, "production", *(*f.stored.Variables)["APP_ENV"].Value)
				settled := s.Plan(config)
				assert.True(t, settled.Empty(), "%s", settled)
			})
		}
	}
	// Terraform stops the apply when the final plan replaces what the first one updated: nothing was deleted by then.
	t.Run("another project", func(t *testing.T) {
		f, s := releaseDefinitionLifecycleImported(t)
		require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(unknown, releaseDefinitionLifecycleDescribe("changed"))).RequiresReplace)
		final := s.Resolve(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleProject("Contoso"), releaseDefinitionLifecycleDescribe("changed")))
		assert.Equal(t, []string{"project_id"}, final.RequiresReplace)
		assert.Empty(t, f.sent)
	})
}
