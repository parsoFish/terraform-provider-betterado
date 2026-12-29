//go:build all || resource_release_definition

package release

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
// another resource) does not replace a definition in which nothing else changes; with another change it does, as it may
// turn out to be another project.
func TestReleaseDefinitionProject_unknownWhenPlanning(t *testing.T) {
	unknown := releaseDefinitionLifecycleProject(upgradetest.Unknown)
	_, s := releaseDefinitionLifecycleImported(t)
	plan := s.Plan(releaseDefinitionLifecycleConfig(unknown))
	assert.True(t, plan.Empty(), "%s", plan)
	assert.Empty(t, plan.Warnings)

	plan = s.Plan(releaseDefinitionLifecycleConfig(unknown, releaseDefinitionLifecycleDescribe("changed")))
	require.Empty(t, plan.Errors)
	assert.Equal(t, []string{"project_id"}, plan.RequiresReplace)
	require.Len(t, plan.Warnings, 1)
	assert.Contains(t, plan.Warnings[0], "are lost")
}
