//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestUnitWorkItemTypesDataSource_ReadsBehaviorsStatesAndLayoutPerType(t *testing.T) {
	mock, agg := witMock(t)
	seen := map[workitemtrackingprocess.GetWorkItemTypeExpand]int{}

	epic, bug := "Microsoft.VSTS.WorkItemTypes.Epic", "Microsoft.VSTS.WorkItemTypes.Bug"
	layoutTypes := []workitemtrackingprocess.ProcessWorkItemType{
		{ReferenceName: strPtr(epic), Name: strPtr("Epic"), Layout: layoutWorkItemType().Layout},
		{ReferenceName: strPtr(bug), Name: strPtr("Bug"), Layout: &workitemtrackingprocess.FormLayout{}},
	}
	// The expansions come back in a different order and with different types missing: they are
	// matched by reference name, not by position.
	stateTypes := []workitemtrackingprocess.ProcessWorkItemType{
		{ReferenceName: strPtr(bug), States: statesWorkItemType().States},
	}
	behaviorTypes := []workitemtrackingprocess.ProcessWorkItemType{
		{ReferenceName: strPtr(bug), Behaviors: behaviorsWorkItemType().Behaviors},
		{ReferenceName: strPtr(epic), Behaviors: behaviorsWorkItemType().Behaviors},
	}
	mock.EXPECT().GetProcessWorkItemTypes(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessWorkItemTypesArgs) (*[]workitemtrackingprocess.ProcessWorkItemType, error) {
			require.NotNil(t, args.Expand)
			assert.Equal(t, testWitProcessID, args.ProcessId.String())
			seen[*args.Expand]++
			switch *args.Expand {
			case workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout:
				return &layoutTypes, nil
			case workitemtrackingprocess.GetWorkItemTypeExpandValues.States:
				return &stateTypes, nil
			case workitemtrackingprocess.GetWorkItemTypeExpandValues.Behaviors:
				return &behaviorTypes, nil
			}
			t.Errorf("unexpected expand %q", *args.Expand)
			return nil, nil
		},
	).Times(3)
	ds := configureDS(t, NewWorkItemTypesDataSource(), agg)

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(testWitProcessID)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	for _, expand := range []workitemtrackingprocess.GetWorkItemTypeExpand{
		workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
		workitemtrackingprocess.GetWorkItemTypeExpandValues.States,
		workitemtrackingprocess.GetWorkItemTypeExpandValues.Behaviors,
	} {
		assert.Equal(t, 1, seen[expand], "expand=%s asked once", expand)
	}

	var model workItemTypesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.WorkItemTypes.Elements(), 2)
	for _, e := range model.WorkItemTypes.Elements() {
		attrs := e.(types.Object).Attributes()
		behaviors := attrs["behaviors"].(types.List)
		states := attrs["states"].(types.List)
		layout := attrs["layout"].(types.Object)
		pages := layout.Attributes()["pages"].(types.List)
		switch attrs["reference_name"].(types.String).ValueString() {
		case epic:
			assert.Len(t, behaviors.Elements(), 1)
			assert.Empty(t, states.Elements(), "a type absent from the states expansion has no states")
			assert.Len(t, pages.Elements(), 1)
			assert.Len(t, layout.Attributes()["system_controls"].(types.List).Elements(), 1)
			assert.Len(t, layout.Attributes()["extensions"].(types.List).Elements(), 1)
		case bug:
			assert.Len(t, behaviors.Elements(), 1)
			require.Len(t, states.Elements(), 1)
			assert.Equal(t, types.StringValue("New"), states.Elements()[0].(types.Object).Attributes()["name"])
			assert.Empty(t, pages.Elements())
		default:
			t.Errorf("unexpected work item type %v", attrs["reference_name"])
		}
	}
}

func TestUnitWorkItemTypesDataSource_ExpansionErrorIsReported(t *testing.T) {
	for name, failOn := range map[string]workitemtrackingprocess.GetWorkItemTypeExpand{
		"layout":    workitemtrackingprocess.GetWorkItemTypeExpandValues.Layout,
		"states":    workitemtrackingprocess.GetWorkItemTypeExpandValues.States,
		"behaviors": workitemtrackingprocess.GetWorkItemTypeExpandValues.Behaviors,
	} {
		t.Run(name, func(t *testing.T) {
			mock, agg := witMock(t)
			mock.EXPECT().GetProcessWorkItemTypes(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args workitemtrackingprocess.GetProcessWorkItemTypesArgs) (*[]workitemtrackingprocess.ProcessWorkItemType, error) {
					if *args.Expand == failOn {
						return nil, errors.New("boom")
					}
					return &[]workitemtrackingprocess.ProcessWorkItemType{}, nil
				},
			).AnyTimes()
			resp := runDataSourceRead(t, configureDS(t, NewWorkItemTypesDataSource(), agg), map[string]tftypes.Value{"process_id": strCfg(testWitProcessID)})
			assert.Equal(t, []string{"Read error"}, errorSummaries(resp))
		})
	}
}
