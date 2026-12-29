package release

import (
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionPriorStage finds the prior stage that the planned stage at index i is: the one of the same name, or
// the one it was renamed from, wherever it is in the list. A rename is seen only when the planned stage is the only one
// with a new name and only one prior name is gone; removing a stage while adding another looks the same.
// It returns -1 for a new stage and when it cannot tell, as with a name that is not known yet.
func releaseDefinitionPriorStage(planned, prior []types.String, i int) int {
	if planned[i].IsUnknown() {
		return -1
	}
	if slices.Contains(prior, planned[i]) {
		if releaseDefinitionOnlyIndex(planned, planned[i]) == i {
			return releaseDefinitionOnlyIndex(prior, planned[i])
		}
		return -1
	}
	if slices.ContainsFunc(planned, types.String.IsUnknown) {
		return -1
	}
	gone := -1
	for at, name := range prior {
		if slices.Contains(planned, name) {
			continue
		}
		if gone >= 0 {
			return -1
		}
		gone = at
	}
	for at, name := range planned {
		if at != i && !slices.Contains(prior, name) {
			return -1
		}
	}
	return gone
}

// releaseDefinitionOnlyIndex is the index of the one element equal to name, -1 when there is none or more than one.
func releaseDefinitionOnlyIndex(names []types.String, name types.String) int {
	at := slices.Index(names, name)
	if at >= 0 && slices.Contains(names[at+1:], name) {
		return -1
	}
	return at
}

// releaseDefinitionStageNamesAndIDs lists the name and the id of each stage; 0 for an id that is not known.
func releaseDefinitionStageNamesAndIDs(stages types.List) (names []types.String, ids []int64) {
	for _, v := range stages.Elements() {
		name := types.StringUnknown() // of a stage that is not known at all
		var id types.Int64
		if stage, ok := v.(types.Object); ok && !stage.IsUnknown() {
			name, _ = stage.Attributes()["name"].(types.String)
			id, _ = stage.Attributes()["id"].(types.Int64)
		}
		names = append(names, name)
		ids = append(ids, id.ValueInt64())
	}
	return names, ids
}

// releaseDefinitionWithTriggerIDs returns the stages with the ids of the definition and of the stage on each of their
// triggers, as the service holds them. It fills them in only for a new stage: from a stage sent with its id, it drops a
// trigger sent without them. A stage id that the configuration sets is kept.
func releaseDefinitionWithTriggerIDs(envs *[]releaseapi.ReleaseDefinitionEnvironment, defID int) *[]releaseapi.ReleaseDefinitionEnvironment {
	if envs == nil {
		return nil
	}
	result := slices.Clone(*envs)
	for i, env := range result {
		if env.EnvironmentTriggers == nil {
			continue
		}
		triggers := slices.Clone(*env.EnvironmentTriggers)
		for t := range triggers {
			triggers[t].ReleaseDefinitionId = &defID
			if converter.ToInt(triggers[t].DefinitionEnvironmentId, 0) == 0 {
				triggers[t].DefinitionEnvironmentId = env.Id
			}
		}
		result[i].EnvironmentTriggers = &triggers
	}
	return &result
}

// releaseDefinitionSetStageIDs gives each stage about to be saved the id it has on the service. A stage sent without one
// may be taken for a new stage, without the stored secrets, permissions and history of the one it replaces.
func releaseDefinitionSetStageIDs(envs, live *[]releaseapi.ReleaseDefinitionEnvironment, state types.List) {
	if envs == nil || live == nil {
		return
	}
	name := func(env releaseapi.ReleaseDefinitionEnvironment) types.String {
		return types.StringValue(converter.ToString(env.Name, ""))
	}
	var planned, liveNames []types.String
	for _, env := range *envs {
		planned = append(planned, name(env))
	}
	for _, env := range *live {
		liveNames = append(liveNames, name(env))
	}
	stateNames, stateIDs := releaseDefinitionStageNamesAndIDs(state)
	for i := range *envs {
		env := &(*envs)[i]
		env.Id = nil
		if at := releaseDefinitionOnlyIndex(liveNames, planned[i]); at >= 0 && releaseDefinitionOnlyIndex(planned, planned[i]) == i {
			env.Id = (*live)[at].Id
			continue
		}
		at := releaseDefinitionPriorStage(planned, stateNames, i)
		if at < 0 {
			continue
		}
		for _, l := range *live {
			if l.Id != nil && int64(*l.Id) == stateIDs[at] && name(l).Equal(stateNames[at]) {
				env.Id = l.Id
			}
		}
	}
}
