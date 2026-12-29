//go:build all || resource_release_definition

package release

import (
	"testing"

	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestReleaseDefinitionVariables_portalEditIsDetected: Read takes a plain variable from the service at both scopes, so
// the plan shows an edit made in the portal.
func TestReleaseDefinitionVariables_portalEditIsDetected(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	f.edit(func(def *releaseapi.ReleaseDefinition) {
		(*def.Variables)["APP_ENV"] = releaseapi.ConfigurationVariableValue{Value: converter.String("staging")}
		(*(*def.Environments)[0].Variables)["REGION"] = releaseapi.ConfigurationVariableValue{Value: converter.String("use")}
	})
	plan := s.Plan(releaseDefinitionLifecycleConfig())
	require.Empty(t, plan.Errors)
	assert.Contains(t, plan.Diffs, `variables["APP_ENV"].value`)
	assert.Contains(t, plan.Diffs, `stages[0].variables["REGION"].value`)
	assert.Equal(t, "staging", s.StateString("variables", "APP_ENV", "value"))

	require.Empty(t, s.Apply().Errors)
	assert.Equal(t, "production", s.StateString("variables", "APP_ENV", "value"))
	settled := s.Plan(releaseDefinitionLifecycleConfig())
	assert.True(t, settled.Empty(), "%s", settled)
}

// TestReleaseDefinitionVariables_secretAndPlainChange: a value kept in state is only trusted while the variable stays secret.
func TestReleaseDefinitionVariables_secretAndPlainChange(t *testing.T) {
	t.Run("a secret made plain in the portal is read", func(t *testing.T) {
		f, s := releaseDefinitionLifecycleImported(t)
		withSecret := releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleSetVariable("SIGNING_KEY", map[string]any{"is_secret": true, "value": "new"}))
		require.Empty(t, s.Plan(withSecret).Errors)
		require.Empty(t, s.Apply().Errors)
		f.edit(func(def *releaseapi.ReleaseDefinition) {
			(*def.Variables)["SIGNING_KEY"] = releaseapi.ConfigurationVariableValue{Value: converter.String("visible")}
		})
		plan := s.Plan(withSecret)
		assert.Equal(t, "visible", s.StateString("variables", "SIGNING_KEY", "value"))
		assert.Contains(t, plan.Diffs, `variables["SIGNING_KEY"].is_secret`)
	})
	t.Run("a plain variable made secret in the portal is not known", func(t *testing.T) {
		f, s := releaseDefinitionLifecycleImported(t)
		f.edit(func(def *releaseapi.ReleaseDefinition) {
			(*def.Variables)["APP_ENV"] = releaseapi.ConfigurationVariableValue{Value: converter.String("hidden"), IsSecret: converter.Bool(true)}
		})
		plan := s.Plan(releaseDefinitionLifecycleConfig())
		assert.Empty(t, s.StateString("variables", "APP_ENV", "value"))
		assert.Contains(t, plan.Diffs, `variables["APP_ENV"].is_secret`)
	})
	t.Run("a plain variable made secret in the configuration is sent and kept", func(t *testing.T) {
		f, s := releaseDefinitionLifecycleImported(t)
		config := releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleSetVariable("APP_ENV", map[string]any{"is_secret": true, "value": "production"}))
		require.Empty(t, s.Plan(config).Errors)
		require.Empty(t, s.Apply().Errors)
		sent := releaseDefinitionSentVariable(t, releaseDefinitionLifecycleLastSent(t, f), "APP_ENV")
		assert.Equal(t, "production", sent["value"])
		assert.Equal(t, true, sent["isSecret"])
		settled := s.Plan(config)
		assert.True(t, settled.Empty(), "%s", settled)
	})
}
