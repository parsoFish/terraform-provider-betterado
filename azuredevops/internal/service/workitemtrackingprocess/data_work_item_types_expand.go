package workitemtrackingprocess

// data_work_item_types_expand.go — reads every work item type of a process with every expansion
// the API offers, for the workitemtypes data source.

import (
	"context"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// witTypesFetchExpanded lists the work item types of a process once per expansion (the API
// accepts one expand value per request) and returns the layout response with the states and
// behaviors of the same type merged in, matched by reference name.
func witTypesFetchExpanded(ctx context.Context, c *client.AggregatedClient, processID string) ([]workitemtrackingprocess.ProcessWorkItemType, error) {
	list := func(expand workitemtrackingprocess.GetWorkItemTypeExpand) ([]workitemtrackingprocess.ProcessWorkItemType, error) {
		wits, err := c.WorkItemTrackingProcessClient.GetProcessWorkItemTypes(ctx, workitemtrackingprocess.GetProcessWorkItemTypesArgs{
			ProcessId: converter.UUID(processID),
			Expand:    &expand,
		})
		if err != nil || wits == nil {
			return nil, err
		}
		return *wits, nil
	}

	withLayout, err := list(workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout)
	if err != nil {
		return nil, err
	}
	withStates, err := list(workitemtrackingprocess.GetWorkItemTypeExpandValues.States)
	if err != nil {
		return nil, err
	}
	withBehaviors, err := list(workitemtrackingprocess.GetWorkItemTypeExpandValues.Behaviors)
	if err != nil {
		return nil, err
	}

	statesByType := make(map[string]*[]workitemtrackingprocess.WorkItemStateResultModel, len(withStates))
	for _, w := range withStates {
		statesByType[witTypesKey(w.ReferenceName)] = w.States
	}
	behaviorsByType := make(map[string]*[]workitemtrackingprocess.WorkItemTypeBehavior, len(withBehaviors))
	for _, w := range withBehaviors {
		behaviorsByType[witTypesKey(w.ReferenceName)] = w.Behaviors
	}

	merged := make([]workitemtrackingprocess.ProcessWorkItemType, 0, len(withLayout))
	for _, w := range withLayout {
		key := witTypesKey(w.ReferenceName)
		w.States = statesByType[key]
		w.Behaviors = behaviorsByType[key]
		merged = append(merged, w)
	}
	return merged, nil
}

func witTypesKey(referenceName *string) string {
	return strings.ToLower(witStrVal(referenceName))
}
