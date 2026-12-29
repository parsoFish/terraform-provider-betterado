//go:build all || resource_release_definition

package release

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/require"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
)

const (
	releaseDefinitionLifecycleProjectID = "11111111-1111-1111-1111-111111111111"
	releaseDefinitionLifecycleImportID  = releaseDefinitionLifecycleProjectID + "/12"
)

// releaseDefinitionLifecycleFake holds one definition the way the service does: it masks secret values on read, refuses
// a save of an old revision and replaces the whole definition on a save. A stage is the one that has the id sent: a stage
// sent without one is new, gets a new id and has none of the secrets stored before. The triggers of a new stage get the ids
// of the definition and the stage; one sent without them on a stage it has is dropped, as seen live. That a secret saved without a value keeps the
// stored one was seen live after an import; that one saved with "" is erased is this fake's assumption.
type releaseDefinitionLifecycleFake struct {
	releaseapi.Client
	t      *testing.T
	stored releaseapi.ReleaseDefinition
	sent   []map[string]any // the JSON body of each save
	gets   int

	lastStageID int
	lookups     int // of a project
	lookupErr   error
}

func releaseDefinitionLifecycleCopy[T any](t *testing.T, in T) T {
	t.Helper()
	b, err := json.Marshal(in)
	require.NoError(t, err)
	var out T
	require.NoError(t, json.Unmarshal(b, &out))
	return out
}

func releaseDefinitionLifecycleVariables(def *releaseapi.ReleaseDefinition) []*map[string]releaseapi.ConfigurationVariableValue {
	out := []*map[string]releaseapi.ConfigurationVariableValue{def.Variables}
	for i := range *def.Environments {
		out = append(out, (*def.Environments)[i].Variables)
	}
	return out
}

func (f *releaseDefinitionLifecycleFake) masked() *releaseapi.ReleaseDefinition {
	def := releaseDefinitionLifecycleCopy(f.t, f.stored)
	for _, vars := range releaseDefinitionLifecycleVariables(&def) {
		if vars == nil {
			continue
		}
		for name, v := range *vars {
			if converter.ToBool(v.IsSecret, false) {
				v.Value = nil
				(*vars)[name] = v
			}
		}
	}
	return &def
}

func (f *releaseDefinitionLifecycleFake) GetReleaseDefinition(context.Context, releaseapi.GetReleaseDefinitionArgs) (*releaseapi.ReleaseDefinition, error) {
	f.gets++
	return f.masked(), nil
}

func (f *releaseDefinitionLifecycleFake) UpdateReleaseDefinition(_ context.Context, args releaseapi.UpdateReleaseDefinitionArgs) (*releaseapi.ReleaseDefinition, error) {
	f.sent = append(f.sent, releaseDefinitionLifecycleBody(f.t, args.ReleaseDefinition))
	if args.ReleaseDefinition.Revision == nil || *args.ReleaseDefinition.Revision != *f.stored.Revision {
		return nil, azuredevops.WrappedError{
			StatusCode: converter.Int(400), TypeKey: converter.String("InvalidRequestException"),
			Message: converter.String("You are using an old copy of the release pipeline. Refresh your copy and try again."),
		}
	}
	next := releaseDefinitionLifecycleCopy(f.t, *args.ReleaseDefinition)
	next.Revision = converter.Int(*f.stored.Revision + 1)
	keepSecrets := func(vars, before *map[string]releaseapi.ConfigurationVariableValue) {
		if vars == nil || before == nil {
			return
		}
		for name, v := range *vars {
			if was, ok := (*before)[name]; ok && converter.ToBool(v.IsSecret, false) && v.Value == nil && converter.ToBool(was.IsSecret, false) {
				v.Value = was.Value
				(*vars)[name] = v
			}
		}
	}
	keepSecrets(next.Variables, f.stored.Variables)
	for i := range *next.Environments {
		env := &(*next.Environments)[i]
		var before *map[string]releaseapi.ConfigurationVariableValue
		found := false
		for _, was := range *f.stored.Environments {
			if env.Id != nil && *env.Id == *was.Id {
				before, found = was.Variables, true
			}
		}
		if !found {
			require.Nil(f.t, env.Id, "a stage was sent with an id the service does not have")
			f.lastStageID++
			env.Id = converter.Int(f.lastStageID)
			if env.EnvironmentTriggers != nil {
				for t := range *env.EnvironmentTriggers {
					(*env.EnvironmentTriggers)[t].ReleaseDefinitionId = f.stored.Id
					(*env.EnvironmentTriggers)[t].DefinitionEnvironmentId = env.Id
				}
			}
		} else if env.EnvironmentTriggers != nil {
			*env.EnvironmentTriggers = slices.DeleteFunc(*env.EnvironmentTriggers, func(trigger releaseapi.EnvironmentTrigger) bool {
				return trigger.DefinitionEnvironmentId == nil
			})
		}
		keepSecrets(env.Variables, before)
	}
	f.stored = next
	return f.masked(), nil
}

func (f *releaseDefinitionLifecycleFake) GetDefinitionTags(context.Context, releaseapi.GetDefinitionTagsArgs) (*[]string, error) {
	return &[]string{}, nil
}

// edit changes the definition as somebody in the portal would.
func (f *releaseDefinitionLifecycleFake) edit(change func(def *releaseapi.ReleaseDefinition)) {
	change(&f.stored)
	f.stored.Revision = converter.Int(*f.stored.Revision + 1)
}

func releaseDefinitionLifecycleBody(t *testing.T, def *releaseapi.ReleaseDefinition) map[string]any {
	t.Helper()
	b, err := json.Marshal(def)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(b, &out))
	return out
}

type releaseDefinitionLifecycleCore struct {
	core.Client
	projects map[string]string // name to id
	fake     *releaseDefinitionLifecycleFake
}

func (c releaseDefinitionLifecycleCore) GetProject(_ context.Context, args core.GetProjectArgs) (*core.TeamProject, error) {
	c.fake.lookups++
	if c.fake.lookupErr != nil {
		return nil, c.fake.lookupErr
	}
	id, ok := c.projects[*args.ProjectId]
	if !ok {
		return nil, azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("TF200016: The project does not exist.")}
	}
	parsed := uuid.MustParse(id)
	return &core.TeamProject{Id: &parsed, Name: args.ProjectId}, nil
}

// newReleaseDefinitionLifecycle returns a fake that holds a definition with a plain and a secret variable at both scopes
// and an artifact pinned to build 901, and a session for it with no state yet.
func newReleaseDefinitionLifecycle(t *testing.T) (*releaseDefinitionLifecycleFake, *upgradetest.Session) {
	t.Helper()
	ref := func(id, name string) releaseapi.ArtifactSourceReference {
		return releaseapi.ArtifactSourceReference{Id: &id, Name: &name}
	}
	f := &releaseDefinitionLifecycleFake{t: t, lastStageID: 40, stored: releaseapi.ReleaseDefinition{
		Id: converter.Int(12), Revision: converter.Int(7), Name: converter.String("app-release"), Path: converter.String(`\`),
		Description: converter.String("d"), ReleaseNameFormat: converter.String("Release-$(rev:r)"),
		Variables: &map[string]releaseapi.ConfigurationVariableValue{
			"APP_ENV":     {Value: converter.String("production")},
			"SIGNING_KEY": {Value: converter.String("REAL"), IsSecret: converter.Bool(true)},
		},
		Environments: &[]releaseapi.ReleaseDefinitionEnvironment{{
			Id: converter.Int(31), Name: converter.String("Production"), Rank: converter.Int(1),
			Variables: &map[string]releaseapi.ConfigurationVariableValue{
				"REGION":       {Value: converter.String("aue")},
				"DEPLOY_TOKEN": {Value: converter.String("STAGEREAL"), IsSecret: converter.Bool(true)},
			},
		}},
		Artifacts: &[]releaseapi.Artifact{{
			Alias: converter.String("_build"), Type: converter.String("Build"), IsPrimary: converter.Bool(true),
			DefinitionReference: &map[string]releaseapi.ArtifactSourceReference{
				"definition":             ref("44", "ci"),
				"project":                ref(releaseDefinitionLifecycleProjectID, "proj"),
				"defaultVersionType":     ref("specificVersionType", "Specific version"),
				"defaultVersionSpecific": ref("901", "20240101.1"),
			},
		}},
	}}
	agg := &client.AggregatedClient{
		ReleaseClient: f,
		CoreClient: releaseDefinitionLifecycleCore{fake: f, projects: map[string]string{
			"Fabrikam": releaseDefinitionLifecycleProjectID, "Contoso": "22222222-2222-2222-2222-222222222222",
		}},
	}
	return f, upgradetest.NewSession(t, NewReleaseDefinitionResource, agg)
}

// releaseDefinitionLifecycleImported is newReleaseDefinitionLifecycle after an import.
func releaseDefinitionLifecycleImported(t *testing.T) (*releaseDefinitionLifecycleFake, *upgradetest.Session) {
	t.Helper()
	f, s := newReleaseDefinitionLifecycle(t)
	require.Empty(t, s.Import(releaseDefinitionLifecycleImportID).Errors)
	return f, s
}

// releaseDefinitionLifecycleConfig is the configuration that matches the fake's definition, with the variables that
// generated configuration would hold (no value for a secret), changed by each function.
func releaseDefinitionLifecycleConfig(changes ...func(config, stage, artifact map[string]any)) map[string]any {
	stage := map[string]any{
		"name": "Production", "rank": 1,
		"variables": map[string]any{
			"REGION":       map[string]any{"value": "aue"},
			"DEPLOY_TOKEN": map[string]any{"is_secret": true},
		},
	}
	artifact := map[string]any{
		"alias": "_build", "type": "Build", "is_primary": true,
		"definition_reference": map[string]any{"definition": "44", "project": releaseDefinitionLifecycleProjectID},
	}
	config := map[string]any{
		"name": "app-release", "project_id": releaseDefinitionLifecycleProjectID, "description": "d",
		"release_name_format": "Release-$(rev:r)",
		"variables": map[string]any{
			"APP_ENV":     map[string]any{"value": "production"},
			"SIGNING_KEY": map[string]any{"is_secret": true},
		},
		"stages":   []any{stage},
		"artifact": []any{artifact},
	}
	for _, change := range changes {
		change(config, stage, artifact)
	}
	return config
}

func releaseDefinitionLifecycleDescribe(text string) func(config, stage, artifact map[string]any) {
	return func(config, _, _ map[string]any) { config["description"] = text }
}

func releaseDefinitionLifecycleSetVariable(name string, value map[string]any) func(config, stage, artifact map[string]any) {
	return func(config, _, _ map[string]any) { config["variables"].(map[string]any)[name] = value }
}

// releaseDefinitionLifecycleLastSent is the last body saved.
func releaseDefinitionLifecycleLastSent(t *testing.T, f *releaseDefinitionLifecycleFake) map[string]any {
	t.Helper()
	require.NotEmpty(t, f.sent, "nothing was saved")
	return f.sent[len(f.sent)-1]
}

func releaseDefinitionSentVariable(t *testing.T, scope map[string]any, name string) map[string]any {
	t.Helper()
	v, ok := scope["variables"].(map[string]any)[name].(map[string]any)
	require.True(t, ok, "%s was not sent", name)
	return v
}

func releaseDefinitionSentStage(t *testing.T, body map[string]any, i int) map[string]any {
	t.Helper()
	return body["environments"].([]any)[i].(map[string]any)
}
