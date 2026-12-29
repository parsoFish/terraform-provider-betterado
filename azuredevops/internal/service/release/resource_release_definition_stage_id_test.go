//go:build all || resource_release_definition

package release

import (
	"testing"

	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
)

func releaseDefinitionStageWithSecret(name any, rank int) map[string]any {
	return map[string]any{"name": name, "rank": rank, "variables": map[string]any{"TOKEN": map[string]any{"is_secret": true}}}
}

// releaseDefinitionTwoStages is an imported definition with the stages QA (31) and Prod (32), each with a secret TOKEN.
func releaseDefinitionTwoStages(t *testing.T) (*releaseDefinitionLifecycleFake, *upgradetest.Session) {
	t.Helper()
	f, s := newReleaseDefinitionLifecycle(t)
	env := func(id, rank int, name, secret string) releaseapi.ReleaseDefinitionEnvironment {
		return releaseapi.ReleaseDefinitionEnvironment{
			Id: &id, Rank: &rank, Name: &name,
			Variables: &map[string]releaseapi.ConfigurationVariableValue{"TOKEN": {Value: &secret, IsSecret: converter.Bool(true)}},
		}
	}
	f.stored.Environments = &[]releaseapi.ReleaseDefinitionEnvironment{env(31, 1, "QA", "qa"), env(32, 2, "Prod", "prod")}
	require.Empty(t, s.Import(releaseDefinitionLifecycleImportID).Errors)
	return f, s
}

// TestReleaseDefinitionUpdate_stagesKeepTheirIDs: a save sends each stage with the id it has on the service, matched by
// name, so its stored secrets, permissions and history stay with it when stages are reordered, added or renamed.
func TestReleaseDefinitionUpdate_stagesKeepTheirIDs(t *testing.T) {
	stage := releaseDefinitionStageWithSecret
	for name, tc := range map[string]struct {
		stages  []any
		sent    []any             // the ids sent, nil for none
		secrets map[string]string // what the fake then stores, by stage
	}{
		"unchanged":            {[]any{stage("QA", 1), stage("Prod", 2)}, []any{31.0, 32.0}, map[string]string{"QA": "qa", "Prod": "prod"}},
		"reordered":            {[]any{stage("Prod", 1), stage("QA", 2)}, []any{32.0, 31.0}, map[string]string{"QA": "qa", "Prod": "prod"}},
		"one added in front":   {[]any{stage("Dev", 1), stage("QA", 2), stage("Prod", 3)}, []any{nil, 31.0, 32.0}, map[string]string{"QA": "qa", "Prod": "prod", "Dev": ""}},
		"one removed":          {[]any{stage("Prod", 1)}, []any{32.0}, map[string]string{"Prod": "prod"}},
		"renamed":              {[]any{stage("QA", 1), stage("Live", 2)}, []any{31.0, 32.0}, map[string]string{"QA": "qa", "Live": "prod"}},
		"renamed and moved":    {[]any{stage("Prod", 1), stage("Live", 2)}, []any{32.0, 31.0}, map[string]string{"Prod": "prod", "Live": "qa"}},
		"all renamed":          {[]any{stage("Live", 1), stage("Test", 2)}, []any{nil, nil}, map[string]string{"Live": "", "Test": ""}},
		"renamed and added":    {[]any{stage("QA", 1), stage("Live", 2), stage("DR", 3)}, []any{31.0, nil, nil}, map[string]string{"QA": "qa", "Live": "", "DR": ""}},
		"removed and replaced": {[]any{stage("Live", 1)}, []any{nil}, map[string]string{"Live": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			f, s := releaseDefinitionTwoStages(t)
			config := releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleDescribe("changed"), func(config, _, _ map[string]any) {
				config["stages"] = tc.stages
				delete(config, "artifact")
			})
			require.Empty(t, s.Plan(config).Errors)
			require.Empty(t, s.Apply().Errors)

			var ids []any
			for _, env := range releaseDefinitionLifecycleLastSent(t, f)["environments"].([]any) {
				ids = append(ids, env.(map[string]any)["id"])
			}
			assert.Equal(t, tc.sent, ids)
			for i, env := range *f.stored.Environments {
				assert.Equal(t, tc.secrets[*env.Name], converter.ToString((*env.Variables)["TOKEN"].Value, ""), *env.Name)
				assert.Equal(t, *env.Id, s.StateInt("stages", i, "id"), "the state has the id of its own stage")
			}
			settled := s.Plan(config)
			assert.True(t, settled.Empty(), "%s", settled)
		})
	}
}

// TestReleaseDefinitionUpdate_keepsStageTriggers: the service fills in the ids of a trigger only for a new stage and drops a
// trigger without them from a stage it has, so a save that sends the id of a stage sends the ids of its triggers too.
func TestReleaseDefinitionUpdate_keepsStageTriggers(t *testing.T) {
	f, s := releaseDefinitionTwoStages(t)
	config := releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleDescribe("changed"), func(config, _, _ map[string]any) {
		var stages []any
		for i, name := range []string{"QA", "Prod", "New"} {
			stage := releaseDefinitionStageWithSecret(name, i+1)
			stage["environment_trigger"] = []any{map[string]any{"trigger_type": "rollbackRedeploy"}}
			stages = append(stages, stage)
		}
		config["stages"] = stages
		delete(config, "artifact")
	})
	require.Empty(t, s.Plan(config).Errors)
	require.Empty(t, s.Apply().Errors)

	sentStageIDs := []any{31.0, 32.0, nil}
	for i := range 3 {
		triggers := releaseDefinitionSentStage(t, releaseDefinitionLifecycleLastSent(t, f), i)["environmentTriggers"].([]any)
		require.Len(t, triggers, 1)
		assert.Equal(t, 12.0, triggers[0].(map[string]any)["releaseDefinitionId"], "sent for stage %d", i)
		assert.Equal(t, sentStageIDs[i], triggers[0].(map[string]any)["definitionEnvironmentId"], "sent for stage %d", i)
		assert.Len(t, *(*f.stored.Environments)[i].EnvironmentTriggers, 1, "stored for stage %d", i)
		assert.Equal(t, 12, s.StateInt("stages", i, "environment_trigger", 0, "release_definition_id"), "in state for stage %d", i)
	}
	settled := s.Plan(config)
	assert.True(t, settled.Empty(), "%s", settled)
}

// TestReleaseDefinitionPlan_unknownStageName: a stage name that is not known when planning can turn out to be a kept, a
// renamed or a new stage, so no id is planned that the final plan could contradict, and no secret is called new or lost.
func TestReleaseDefinitionPlan_unknownStageName(t *testing.T) {
	for name, tc := range map[string]struct {
		first string // the name of the other stage
		final string // what the unknown name turns out to be
		sent  []any
	}{
		"a rename":                   {"QA", "Live", []any{31.0, 32.0}},
		"the name it has":            {"QA", "Prod", []any{31.0, 32.0}},
		"moved":                      {"Prod", "QA", []any{32.0, 31.0}},
		"the other stage renamed":    {"Live", "Prod", []any{31.0, 32.0}},
		"both renamed, no telling":   {"Live", "Test", []any{nil, nil}},
		"the other renamed, swapped": {"Live", "QA", []any{32.0, 31.0}},
	} {
		t.Run(name, func(t *testing.T) {
			f, s := releaseDefinitionTwoStages(t)
			config := func(second any) map[string]any {
				return releaseDefinitionLifecycleConfig(releaseDefinitionLifecycleDescribe("changed"), func(config, _, _ map[string]any) {
					config["stages"] = []any{releaseDefinitionStageWithSecret(tc.first, 1), releaseDefinitionStageWithSecret(second, 2)}
					delete(config, "artifact")
				})
			}
			plan := s.Plan(config(upgradetest.Unknown))
			require.Empty(t, plan.Errors)
			require.Len(t, plan.Warnings, 1)
			assert.Contains(t, plan.Warnings[0], "Secret variables will be saved without a value: ")
			assert.Contains(t, plan.Warnings[0], "TOKEN (stage 2, whose name is not known yet)")

			require.Empty(t, s.Resolve(config(tc.final)).Errors)
			require.Empty(t, s.Apply().Errors)
			var ids []any
			for _, env := range releaseDefinitionLifecycleLastSent(t, f)["environments"].([]any) {
				ids = append(ids, env.(map[string]any)["id"])
			}
			assert.Equal(t, tc.sent, ids)
		})
	}
}
