//go:build all || resource_release_definition

package release

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		"Contoso/12": `project "Contoso"`,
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
