//go:build all || resource_release_definition

package release

import (
	"testing"

	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionLifecycleNoSecrets removes the secrets, whose values can never be compared.
func releaseDefinitionLifecycleNoSecrets(config, stage, _ map[string]any) {
	delete(config["variables"].(map[string]any), "SIGNING_KEY")
	delete(stage["variables"].(map[string]any), "DEPLOY_TOKEN")
}

// TestReleaseDefinitionUpdate_concurrentEditIsNotOverwritten: an edit made between the plan and the apply fails the apply,
// names what changed and is still there afterwards.
func TestReleaseDefinitionUpdate_concurrentEditIsNotOverwritten(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	config := releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleDescribe("changed"))
	require.Empty(t, s.Plan(config).Errors)
	f.edit(func(def *releaseapi.ReleaseDefinition) { def.ReleaseNameFormat = converter.String("Portal-$(rev:r)") })

	applied := s.Apply()
	require.Len(t, applied.Errors, 1)
	assert.Contains(t, applied.Errors[0], "release_name_format")
	assert.Contains(t, applied.Errors[0], "terraform plan")
	assert.Equal(t, "Portal-$(rev:r)", *f.stored.ReleaseNameFormat)
	assert.Equal(t, "d", *f.stored.Description)
}

// TestReleaseDefinitionUpdate_concurrentSecretEditIsNotOverwritten: the service does not show secret values, so a newer
// revision that looks the same may be a rotated secret, which an update that sends a secret would undo.
func TestReleaseDefinitionUpdate_concurrentSecretEditIsNotOverwritten(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	secret := releaseDefinitionLifecycleSetVariable("SIGNING_KEY", map[string]any{"is_secret": true, "value": "old"})
	require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(secret)).Errors)
	require.Empty(t, s.Apply().Errors)
	require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(secret, releaseDefinitionLifecycleDescribe("changed"))).Errors)
	f.edit(func(def *releaseapi.ReleaseDefinition) {
		(*def.Variables)["SIGNING_KEY"] = releaseapi.ConfigurationVariableValue{Value: converter.String("rotated"), IsSecret: converter.Bool(true)}
	})
	require.Len(t, s.Apply().Errors, 1)
	assert.Equal(t, "rotated", *(*f.stored.Variables)["SIGNING_KEY"].Value)
}

// TestReleaseDefinitionUpdate_newerRevisionWithoutAChangeIsRetried: a revision that moved with nothing else (a write that
// only bumps it) still applies.
func TestReleaseDefinitionUpdate_newerRevisionWithoutAChangeIsRetried(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleNoSecrets)).Errors)
	require.Empty(t, s.Apply().Errors)
	require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleNoSecrets, releaseDefinitionLifecycleDescribe("changed"))).Errors)
	f.edit(func(*releaseapi.ReleaseDefinition) {})
	require.Empty(t, s.Apply().Errors)
	assert.Equal(t, "changed", *f.stored.Description)
}

// TestReleaseDefinitionUpdate_concurrentDefaultVersionIsKept: a default version changed between the plan and the apply is
// not in state, so it is no conflict: the newer one is saved.
func TestReleaseDefinitionUpdate_concurrentDefaultVersionIsKept(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleDescribe("changed"))).Errors)
	f.edit(func(def *releaseapi.ReleaseDefinition) {
		(*(*def.Artifacts)[0].DefinitionReference)["defaultVersionSpecific"] = releaseapi.ArtifactSourceReference{Id: converter.String("950")}
	})
	require.Empty(t, s.Apply().Errors)
	assert.Equal(t, "950", releaseDefinitionSentReference(t, f, "defaultVersionSpecific"))
}

// TestReleaseDefinitionUpdate_sameEditIsNoConflict: somebody already made, outside Terraform, the change being applied.
// It goes ahead. A second change made with it is still a conflict.
func TestReleaseDefinitionUpdate_sameEditIsNoConflict(t *testing.T) {
	for name, other := range map[string]bool{"same change": false, "and another": true} {
		t.Run(name, func(t *testing.T) {
			f, s := releaseDefinitionLifecycleImported(t)
			require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleNoSecrets)).Errors)
			require.Empty(t, s.Apply().Errors)
			require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleNoSecrets, func(config, stage, _ map[string]any) {
				config["description"] = "changed"
				stage["variables"].(map[string]any)["REGION"] = map[string]any{"value": "use"}
			})).Errors)
			f.edit(func(def *releaseapi.ReleaseDefinition) {
				def.Description = converter.String("changed")
				vars := *(*def.Environments)[0].Variables
				vars["REGION"] = releaseapi.ConfigurationVariableValue{Value: converter.String("use")}
				if other {
					vars["ADDED"] = releaseapi.ConfigurationVariableValue{Value: converter.String("portal")}
				}
			})
			applied := s.Apply()
			if !other {
				require.Empty(t, applied.Errors)
				assert.Equal(t, "changed", *f.stored.Description)
				return
			}
			require.Len(t, applied.Errors, 1)
			assert.Contains(t, applied.Errors[0], "stages")
			assert.NotContains(t, applied.Errors[0], "description")
			assert.Contains(t, *(*f.stored.Environments)[0].Variables, "ADDED")
		})
	}
}
