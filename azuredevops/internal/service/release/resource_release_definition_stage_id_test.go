//go:build all || resource_release_definition

package release

import (
	"testing"

	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestReleaseDefinitionUpdate_stagesKeepTheirIDs: a save sends each stage with the id it has on the service, matched by
// name, so its stored secrets, permissions and history stay with it when stages are reordered, added or renamed.
func TestReleaseDefinitionUpdate_stagesKeepTheirIDs(t *testing.T) {
	stage := func(name string, rank int) map[string]any {
		return map[string]any{"name": name, "rank": rank, "variables": map[string]any{"TOKEN": map[string]any{"is_secret": true}}}
	}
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
		"replaced and moved":   {[]any{stage("Prod", 1), stage("Live", 2)}, []any{32.0, nil}, map[string]string{"Prod": "prod", "Live": ""}},
		"removed and replaced": {[]any{stage("Live", 1)}, []any{nil}, map[string]string{"Live": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			f, s := newReleaseDefinitionLifecycle(t)
			env := func(id, rank int, name, secret string) releaseapi.ReleaseDefinitionEnvironment {
				return releaseapi.ReleaseDefinitionEnvironment{
					Id: &id, Rank: &rank, Name: &name,
					Variables: &map[string]releaseapi.ConfigurationVariableValue{"TOKEN": {Value: &secret, IsSecret: converter.Bool(true)}},
				}
			}
			f.stored.Environments = &[]releaseapi.ReleaseDefinitionEnvironment{env(31, 1, "QA", "qa"), env(32, 2, "Prod", "prod")}
			require.Empty(t, s.Import(releaseDefinitionLifecycleImportID).Errors)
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
