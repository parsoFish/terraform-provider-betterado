//go:build all || resource_release_definition

package release

import (
	"testing"

	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func releaseDefinitionSentReference(t *testing.T, f *releaseDefinitionLifecycleFake, key string) any {
	t.Helper()
	artifact := releaseDefinitionLifecycleLastSent(t, f)["artifacts"].([]any)[0].(map[string]any)
	ref, ok := artifact["definitionReference"].(map[string]any)[key].(map[string]any)
	if !ok {
		return nil
	}
	return ref["id"]
}

func releaseDefinitionLifecycleSetReference(key, value string) func(config, stage, artifact map[string]any) {
	return func(_, _, artifact map[string]any) {
		artifact["definition_reference"].(map[string]any)[key] = value
	}
}

// TestReleaseDefinitionArtifact_defaultVersionSurvivesAnUpdate: the default version is not shown when the configuration
// does not set it, and an unrelated save, a renamed alias or an artifact left out of the configuration keeps it.
func TestReleaseDefinitionArtifact_defaultVersionSurvivesAnUpdate(t *testing.T) {
	for name, change := range map[string]func(config, stage, artifact map[string]any){
		"unrelated change": func(_, _, _ map[string]any) {},
		"alias renamed":    func(_, _, artifact map[string]any) { artifact["alias"] = "_app" },
		"artifact unset":   func(config, _, _ map[string]any) { delete(config, "artifact") },
	} {
		t.Run(name, func(t *testing.T) {
			f, s := releaseDefinitionLifecycleImported(t)
			config := releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleDescribe("changed"), change)
			require.Empty(t, s.Plan(config).Errors)
			require.Empty(t, s.Apply().Errors)
			assert.Equal(t, "specificVersionType", releaseDefinitionSentReference(t, f, "defaultVersionType"))
			assert.Equal(t, "901", releaseDefinitionSentReference(t, f, "defaultVersionSpecific"))
			settled := s.Plan(config)
			assert.True(t, settled.Empty(), "%s", settled)
		})
	}
}

// TestReleaseDefinitionArtifact_configuredDefaultVersionSettles: a default version the configuration sets is saved, read
// back without a diff, and shows an edit made in the portal.
func TestReleaseDefinitionArtifact_configuredDefaultVersionSettles(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	config := releaseDefinitionLifecycleConfig(
		releaseDefinitionLifecycleSetReference("defaultVersionType", "latestWithBranchAndTagsType"),
		releaseDefinitionLifecycleSetReference("defaultVersionBranch", "main"),
	)
	require.Empty(t, s.Plan(config).Errors)
	require.Empty(t, s.Apply().Errors)
	assert.Equal(t, "latestWithBranchAndTagsType", releaseDefinitionSentReference(t, f, "defaultVersionType"))
	assert.Equal(t, "main", releaseDefinitionSentReference(t, f, "defaultVersionBranch"))
	assert.Nil(t, releaseDefinitionSentReference(t, f, "defaultVersionSpecific"), "a pin of the replaced type is not carried over")
	settled := s.Plan(config)
	require.True(t, settled.Empty(), "%s", settled)

	f.edit(func(def *releaseapi.ReleaseDefinition) {
		other := "release"
		(*(*def.Artifacts)[0].DefinitionReference)["defaultVersionBranch"] = releaseapi.ArtifactSourceReference{Id: &other}
	})
	drift := s.Plan(config)
	assert.Contains(t, drift.Diffs, `artifact[0].definition_reference["defaultVersionBranch"]`)
}

// TestReleaseDefinitionArtifact_partlyConfiguredDefaultVersion: with the type configured as it is, the pin it needs is kept.
func TestReleaseDefinitionArtifact_partlyConfiguredDefaultVersion(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	config := releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleSetReference("defaultVersionType", "specificVersionType"))
	require.Empty(t, s.Plan(config).Errors)
	require.Empty(t, s.Apply().Errors)
	assert.Equal(t, "901", releaseDefinitionSentReference(t, f, "defaultVersionSpecific"))
	settled := s.Plan(config)
	assert.True(t, settled.Empty(), "%s", settled)
}

// TestReleaseDefinitionArtifact_removedDefaultVersionIsRemoved: a default version taken out of the configuration, which the
// plan shows, is not put back from the live definition.
func TestReleaseDefinitionArtifact_removedDefaultVersionIsRemoved(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(
		releaseDefinitionLifecycleSetReference("defaultVersionType", "specificVersionType"),
		releaseDefinitionLifecycleSetReference("defaultVersionSpecific", "901"),
	)).Errors)
	require.Empty(t, s.Apply().Errors)

	plan := s.Plan(releaseDefinitionLifecycleConfig())
	require.Contains(t, plan.Diffs, `artifact[0].definition_reference["defaultVersionType"]`)
	require.Empty(t, s.Apply().Errors)
	assert.Nil(t, releaseDefinitionSentReference(t, f, "defaultVersionType"))
	assert.Nil(t, releaseDefinitionSentReference(t, f, "defaultVersionSpecific"))
}

// TestReleaseDefinitionArtifact_newSourceDropsThePinWithAWarning: build 901 means nothing to another build definition.
func TestReleaseDefinitionArtifact_newSourceDropsThePinWithAWarning(t *testing.T) {
	f, s := releaseDefinitionLifecycleImported(t)
	require.Empty(t, s.Plan(releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleSetReference("definition", "45"))).Errors)
	applied := s.Apply()
	require.Empty(t, applied.Errors)
	require.Len(t, applied.Warnings, 1)
	assert.Contains(t, applied.Warnings[0], "_build")
	assert.Nil(t, releaseDefinitionSentReference(t, f, "defaultVersionSpecific"))
}
