package release

import (
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionPriorStage finds the prior stage that the planned stage at index i is: the one of the same name, or,
// when no stage was added or removed, the one at the same place whose name is gone from the plan (a renamed stage).
// It returns -1 for a new stage, and when it cannot tell.
func releaseDefinitionPriorStage(planned, prior []string, i int) int {
	if at := releaseDefinitionOnlyIndex(prior, planned[i]); at >= 0 {
		if releaseDefinitionOnlyIndex(planned, planned[i]) == i {
			return at
		}
		return -1
	}
	if len(planned) == len(prior) && !slices.Contains(prior, planned[i]) && !slices.Contains(planned, prior[i]) {
		return i
	}
	return -1
}

// releaseDefinitionOnlyIndex is the index of the one element equal to name, -1 when there is none or more than one.
func releaseDefinitionOnlyIndex(names []string, name string) int {
	at := slices.Index(names, name)
	if at >= 0 && slices.Contains(names[at+1:], name) {
		return -1
	}
	return at
}

// releaseDefinitionStageNamesAndIDs lists the name and the id of each stage; 0 for an id that is not known.
func releaseDefinitionStageNamesAndIDs(stages types.List) (names []string, ids []int64) {
	for _, v := range stages.Elements() {
		var name types.String
		var id types.Int64
		if stage, ok := v.(types.Object); ok {
			name, _ = stage.Attributes()["name"].(types.String)
			id, _ = stage.Attributes()["id"].(types.Int64)
		}
		names = append(names, name.ValueString())
		ids = append(ids, id.ValueInt64())
	}
	return names, ids
}

// releaseDefinitionSetStageIDs gives each stage about to be saved the id it has on the service. A stage sent without one
// may be taken for a new stage, without the stored secrets, permissions and history of the one it replaces.
func releaseDefinitionSetStageIDs(envs, live *[]releaseapi.ReleaseDefinitionEnvironment, state types.List) {
	if envs == nil || live == nil {
		return
	}
	name := func(env releaseapi.ReleaseDefinitionEnvironment) string { return converter.ToString(env.Name, "") }
	var planned, liveNames []string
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
			if l.Id != nil && int64(*l.Id) == stateIDs[at] && name(l) == stateNames[at] {
				env.Id = l.Id
			}
		}
	}
}
