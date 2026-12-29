//go:build all || resource_release_definition

package release

import (
	"strings"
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
	assert.Contains(t, plan.Warnings[0], "kept the stored secrets")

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

// TestReleaseDefinitionVariables_secretWarnings: the warning says what will happen to each secret, and never that a
// value which is lost, or may be, is kept.
func TestReleaseDefinitionVariables_secretWarnings(t *testing.T) {
	const (
		unknown   = "Secret variables will be saved without a value"
		notStored = "Secret variables will be created without a value"
		plain     = "Variables become secret without a value"
		notClear  = "An empty value does not clear a stored secret"
	)
	noStageSecret := func(_, stage, _ map[string]any) {
		delete(stage["variables"].(map[string]any), "DEPLOY_TOKEN")
	}
	known := releaseDefinitionLifecycleSetVariable("SIGNING_KEY", map[string]any{"is_secret": true, "value": "known"})
	for name, tc := range map[string]struct {
		create bool
		before func(config, stage, artifact map[string]any) // applied first
		change func(config, stage, artifact map[string]any)
		want   map[string]string // summary to variable
		say    string
	}{
		"create": {create: true, want: map[string]string{notStored: "SIGNING_KEY"}, say: "no stored secret"},
		"replacement": {
			change: releaseDefinitionLifecycleProject("Contoso"),
			want:   map[string]string{notStored: "SIGNING_KEY"}, say: "are lost",
		},
		"replacement with a value in the state only": {
			before: known, change: releaseDefinitionLifecycleProject("Contoso"),
			want: map[string]string{notStored: "SIGNING_KEY"}, say: "are lost",
		},
		"new variable": {
			before: known,
			change: func(config, stage, artifact map[string]any) {
				known(config, stage, artifact)
				config["variables"].(map[string]any)["ADDED"] = map[string]any{"is_secret": true}
			},
			want: map[string]string{notStored: "ADDED"},
		},
		"plain to secret": {
			before: known,
			change: func(config, stage, artifact map[string]any) {
				known(config, stage, artifact)
				config["variables"].(map[string]any)["APP_ENV"] = map[string]any{"is_secret": true}
			},
			want: map[string]string{plain: "APP_ENV"}, say: "is lost",
		},
		"known value set to empty": {
			before: known,
			change: releaseDefinitionLifecycleSetVariable("SIGNING_KEY", map[string]any{"is_secret": true, "value": ""}),
			want:   map[string]string{notClear: "SIGNING_KEY"}, say: "delete the variable",
		},
		"known value left out": {
			before: known, change: func(_, _, _ map[string]any) {},
			want: map[string]string{notClear: "SIGNING_KEY"}, say: "delete the variable",
		},
		"unknown value": {
			change: releaseDefinitionLifecycleDescribe("changed"),
			want:   map[string]string{unknown: "SIGNING_KEY"}, say: "kept the stored secrets",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, s := newReleaseDefinitionLifecycle(t)
			if !tc.create {
				require.Empty(t, s.Import(releaseDefinitionLifecycleImportID).Errors)
			}
			if tc.before != nil {
				require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(noStageSecret, tc.before)).Errors)
				require.Empty(t, s.Apply().Errors)
			}
			if tc.change == nil {
				tc.change = func(_, _, _ map[string]any) {}
			}
			plan := s.Plan(releaseDefinitionLifecycleConfig(noStageSecret, tc.change))
			require.Empty(t, plan.Errors)
			require.Len(t, plan.Warnings, len(tc.want))
			for summary, variable := range tc.want {
				assert.True(t, strings.HasPrefix(plan.Warnings[0], summary+": "), plan.Warnings[0])
				assert.Contains(t, plan.Warnings[0], variable)
			}
			assert.Contains(t, plan.Warnings[0], tc.say)
			assert.NotContains(t, plan.Warnings[0], "expected to")
		})
	}
}
