//go:build all || resource_release_definition

package release

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReleaseDefinitionVariables_warnsBeforeEmptyingAPlainValue: generated configuration has no value for a plain
// variable, which means "": the plan names every value that would be lost, and an explicit "" is taken at its word.
func TestReleaseDefinitionVariables_warnsBeforeEmptyingAPlainValue(t *testing.T) {
	emptied := func(warnings []string) string {
		for _, w := range warnings {
			if strings.HasPrefix(w, "Variable values will be emptied") {
				return w
			}
		}
		return ""
	}
	t.Run("unset", func(t *testing.T) {
		_, s := releaseDefinitionLifecycleImported(t)
		plan := s.Plan(releaseDefinitionLifecycleConfig(func(config, stage, _ map[string]any) {
			config["variables"].(map[string]any)["APP_ENV"] = map[string]any{}
			stage["variables"].(map[string]any)["REGION"] = map[string]any{}
		}))
		require.Empty(t, plan.Errors)
		assert.Contains(t, emptied(plan.Warnings), `APP_ENV, REGION (stage "Production")`)
	})
	t.Run("explicitly empty", func(t *testing.T) {
		_, s := releaseDefinitionLifecycleImported(t)
		plan := s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleSetVariable("APP_ENV", map[string]any{"value": ""})))
		assert.Empty(t, emptied(plan.Warnings))
	})
	t.Run("a secret that becomes plain without a value", func(t *testing.T) {
		_, s := releaseDefinitionLifecycleImported(t)
		plan := s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleSetVariable("SIGNING_KEY", map[string]any{})))
		assert.Contains(t, emptied(plan.Warnings), "SIGNING_KEY")
	})
	t.Run("a renamed stage", func(t *testing.T) {
		_, s := releaseDefinitionLifecycleImported(t)
		plan := s.Plan(releaseDefinitionLifecycleConfig(func(_, stage, _ map[string]any) {
			stage["name"] = "Live"
			stage["variables"].(map[string]any)["REGION"] = map[string]any{}
		}))
		assert.Contains(t, emptied(plan.Warnings), `REGION (stage "Live")`)
	})
}
