//go:build all || resource_build_definition_framework

package build

import (
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
	"github.com/stretchr/testify/assert"
)

// variableUpgradeCase returns the rehearsal case with the variable blocks of the configuration and of
// the 2.0.2 state replaced.
func variableUpgradeCase(t *testing.T, configVars, stateVars []any) upgradetest.Case {
	t.Helper()
	c := buildDefinitionUpgradeCase(t)
	if configVars != nil {
		c.Config["variable"] = configVars
	}
	if stateVars != nil {
		c.State["variable"] = stateVars
	}
	return c
}

func variableUpgradeSpelledState() []any {
	return []any{
		map[string]any{"name": "PLAIN", "value": "one", "secret_value": "", "is_secret": false, "allow_override": true},
		map[string]any{"name": "HIDDEN", "value": "", "secret_value": "made-up-secret-1", "is_secret": true, "allow_override": true},
	}
}

func variableUpgradeConfig(plainOverride bool, hiddenSecret bool, hiddenValue string) []any {
	hidden := map[string]any{"name": "HIDDEN", "is_secret": true, "secret_value": hiddenValue}
	if !hiddenSecret {
		hidden = map[string]any{"name": "HIDDEN", "value": hiddenValue}
	}
	return []any{
		map[string]any{"name": "PLAIN", "value": "one", "allow_override": plainOverride},
		hidden,
	}
}

// A configured attribute whose value is not known yet is a change, whatever the variable blocks
// look like: the plan must not be the state (core would refuse it, or the upstream change be lost).
func TestBuildDefinitionUpgrade_unknownConfiguredAttributeWithSpellingDifferenceIsAChange(t *testing.T) {
	for _, tc := range []struct {
		name  string
		apply func(c upgradetest.Case)
		want  string
	}{
		{"repository.repo_id", func(c upgradetest.Case) {
			c.Config["repository"] = []any{map[string]any{"repo_type": "TfsGit", "repo_id": upgradetest.Unknown, "branch_name": "refs/heads/feature"}}
		}, "repository[0].repo_id"},
		{"name", func(c upgradetest.Case) { c.Config["name"] = upgradetest.Unknown }, "name"},
		{"path", func(c upgradetest.Case) { c.Config["path"] = upgradetest.Unknown }, "path"},
		{"project_id", func(c upgradetest.Case) { c.Config["project_id"] = upgradetest.Unknown }, "project_id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := buildDefinitionUpgradeCase(t)
			tc.apply(c)
			r := upgradetest.Run(t, c)
			assert.Empty(t, r.Errors, "the plan must be one Terraform core accepts")
			assert.Contains(t, r.Diffs, tc.want, "an unknown configured value is a change:\n%s", r)
		})
	}
}

// Everything the service would be asked to change is still a change when the variable blocks
// are also spelled differently from the state.
func TestBuildDefinitionUpgrade_realVariableChangesAreNotMistakenForSpelling(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config []any
	}{
		{"allow_override flipped", variableUpgradeConfig(false, true, "made-up-secret-1")},
		{"secret_value changed", variableUpgradeConfig(true, true, "made-up-secret-2")},
		{"is_secret flipped", variableUpgradeConfig(true, false, "made-up-secret-1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := variableUpgradeCase(t, tc.config, variableUpgradeSpelledState())
			r := upgradetest.Run(t, c)
			assert.Empty(t, r.Errors)
			assert.Contains(t, r.Diffs, "variable[...]", "%s is a write:\n%s", tc.name, r)
		})
	}
}

func TestBuildDefinitionUpgrade_changedAttributeWithSpellingDifferenceIsAWrite(t *testing.T) {
	c := buildDefinitionUpgradeCase(t)
	c.Config["name"] = "renamed-build"
	r := upgradetest.Run(t, c)
	assert.Empty(t, r.Errors)
	assert.Contains(t, r.Diffs, "name")
	assert.Contains(t, r.Diffs, "variable[...]", "the plan is a real update, not the state:\n%s", r)
}

// Two blocks with one name cannot be told apart by name: a difference is never hidden.
func TestBuildDefinitionUpgrade_duplicateVariableNamesAreARealDifference(t *testing.T) {
	state := []any{
		map[string]any{"name": "DUP", "value": "one", "secret_value": "", "is_secret": false, "allow_override": true},
		map[string]any{"name": "DUP", "value": "two", "secret_value": "", "is_secret": false, "allow_override": true},
	}
	config := []any{
		map[string]any{"name": "DUP", "value": "one"},
		map[string]any{"name": "DUP", "value": "two"},
	}
	c := variableUpgradeCase(t, config, state)
	r := upgradetest.Run(t, c)
	assert.Empty(t, r.Errors)
	assert.Contains(t, r.Diffs, "variable[...]", "duplicate names are not folded into one:\n%s", r)
}
