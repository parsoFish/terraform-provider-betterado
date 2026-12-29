//go:build all || resource_release_definition

package release

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReleaseDefinitionVariables_importThenUpdateKeepsSecrets: an update after an import sends a secret Terraform has no
// value for without one, never as "", and the plan names it.
func TestReleaseDefinitionVariables_importThenUpdateKeepsSecrets(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	same := s.Plan(releaseDefinitionLifecycleConfig())
	require.True(t, same.Empty(), "%s", same)
	assert.Empty(t, same.Warnings, "a plan that saves nothing does not warn")

	plan := s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleDescribe("changed")))
	require.Empty(t, plan.Errors)
	require.Len(t, plan.Warnings, 1)
	assert.Contains(t, plan.Warnings[0], "SIGNING_KEY")
	assert.Contains(t, plan.Warnings[0], `DEPLOY_TOKEN (stage "Production")`)
	assert.NotContains(t, plan.Warnings[0], "APP_ENV")

	require.Empty(t, s.Apply().Errors)
	body := releaseDefinitionLifecycleLastSent(t, f)
	for _, sent := range []map[string]any{
		releaseDefinitionSentVariable(t, body, "SIGNING_KEY"),
		releaseDefinitionSentVariable(t, releaseDefinitionSentStage(t, body, 0), "DEPLOY_TOKEN"),
	} {
		assert.Equal(t, true, sent["isSecret"])
		assert.NotContains(t, sent, "value")
	}
	assert.Equal(t, "production", releaseDefinitionSentVariable(t, body, "APP_ENV")["value"])

	settled := s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleDescribe("changed")))
	assert.True(t, settled.Empty(), "%s", settled)
}

// TestReleaseDefinitionVariables_configuredSecretIsSent: a secret with a value is sent with it, on the save that sets it
// and on every later one, and is not warned about.
func TestReleaseDefinitionVariables_configuredSecretIsSent(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	secrets := func(config, stage, _ map[string]any) {
		config["variables"].(map[string]any)["SIGNING_KEY"] = map[string]any{"is_secret": true, "value": "new"}
		stage["variables"].(map[string]any)["DEPLOY_TOKEN"] = map[string]any{"is_secret": true, "value": "newstage"}
	}
	for _, config := range []map[string]any{
		releaseDefinitionLifecycleConfig(secrets),
		releaseDefinitionLifecycleConfig(secrets, releaseDefinitionLifecycleDescribe("later")),
	} {
		plan := s.Plan(config)
		require.Empty(t, plan.Errors)
		assert.Empty(t, plan.Warnings)
		require.False(t, plan.Empty())
		require.Empty(t, s.Apply().Errors)
		body := releaseDefinitionLifecycleLastSent(t, f)
		assert.Equal(t, "new", releaseDefinitionSentVariable(t, body, "SIGNING_KEY")["value"])
		assert.Equal(t, "newstage", releaseDefinitionSentVariable(t, releaseDefinitionSentStage(t, body, 0), "DEPLOY_TOKEN")["value"])
		settled := s.Plan(config)
		require.True(t, settled.Empty(), "%s", settled)
	}
}
