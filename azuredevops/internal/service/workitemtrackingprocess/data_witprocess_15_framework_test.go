//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const witprocess15ProcessID = "adcc42ab-9882-485e-a3ed-7678f01f66bc"

func witprocess15Config(witRefName string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":        strCfg(witprocess15ProcessID),
		"work_item_type_id": strCfg(witRefName),
	}
}

// ── system controls ──────────────────────────────────────────────────────────

func TestUnitSystemControlsDataSource_ReadsEditedControls(t *testing.T) {
	mock, agg := witMock(t)
	processID := uuid.MustParse(witprocess15ProcessID)
	inputs := map[string]interface{}{"Name": "plain", "Count": float64(3)}
	mock.EXPECT().GetSystemControls(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetSystemControlsArgs) (*[]workitemtrackingprocess.Control, error) {
			require.NotNil(t, args.ProcessId)
			require.NotNil(t, args.WitRefName)
			assert.Equal(t, processID, *args.ProcessId)
			assert.Equal(t, "Custom.Thing", *args.WitRefName)
			return &[]workitemtrackingprocess.Control{
				{
					Id: strPtr("System.AreaPath"), ControlType: strPtr("WorkItemClassificationControl"), Label: strPtr("Area"),
					Visible: boolPtr(false), ReadOnly: boolPtr(false), Order: intPtr(2), Inherited: boolPtr(true), Overridden: boolPtr(false),
					IsContribution: boolPtr(false),
				},
				{
					Id: strPtr("Custom.Contributed"), IsContribution: boolPtr(true),
					Contribution: &workitemtrackingprocess.WitContribution{
						ContributionId: strPtr("pub.ext.control"), Height: intPtr(80), Inputs: &inputs, ShowOnDeletedWorkItem: boolPtr(true),
					},
				},
			}, nil
		},
	)
	ds := configureDS(t, NewSystemControlsDataSource(), agg)

	resp := runDataSourceRead(t, ds, witprocess15Config("Custom.Thing"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model systemControlsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, witprocess15ProcessID+"/Custom.Thing", model.ID.ValueString())
	require.Len(t, model.Controls.Elements(), 2)

	first := model.Controls.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "System.AreaPath", first["id"].(types.String).ValueString())
	assert.Equal(t, "WorkItemClassificationControl", first["control_type"].(types.String).ValueString())
	assert.Equal(t, "Area", first["label"].(types.String).ValueString())
	assert.False(t, first["visible"].(types.Bool).ValueBool())
	assert.False(t, first["visible"].(types.Bool).IsNull())
	assert.Equal(t, int64(2), first["order"].(types.Int64).ValueInt64())
	assert.True(t, first["inherited"].(types.Bool).ValueBool())
	assert.True(t, first["watermark"].(types.String).IsNull(), "a property the API omits is null")
	assert.Empty(t, first["contribution"].(types.List).Elements())

	second := model.Controls.Elements()[1].(types.Object).Attributes()
	contribution := second["contribution"].(types.List).Elements()
	require.Len(t, contribution, 1)
	cAttrs := contribution[0].(types.Object).Attributes()
	assert.Equal(t, "pub.ext.control", cAttrs["contribution_id"].(types.String).ValueString())
	assert.Equal(t, int64(80), cAttrs["height"].(types.Int64).ValueInt64())
	assert.True(t, cAttrs["show_on_deleted_work_item"].(types.Bool).ValueBool())
	got := map[string]attr.Value(cAttrs["inputs"].(types.Map).Elements())
	assert.Equal(t, types.StringValue("plain"), got["Name"])
	assert.Equal(t, types.StringValue("3"), got["Count"], "a non-string input is its JSON text")
}

func TestUnitSystemControlsDataSource_NoEditedControlsIsEmptyList(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetSystemControls(gomock.Any(), gomock.Any()).Return(&[]workitemtrackingprocess.Control{}, nil)
	ds := configureDS(t, NewSystemControlsDataSource(), agg)

	resp := runDataSourceRead(t, ds, witprocess15Config("Custom.Thing"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model systemControlsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Controls.IsNull())
	assert.Empty(t, model.Controls.Elements())
}

func TestUnitSystemControlsDataSource_NotFound(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetSystemControls(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	ds := configureDS(t, NewSystemControlsDataSource(), agg)

	resp := runDataSourceRead(t, ds, witprocess15Config("Custom.Gone"))
	assert.Equal(t, []string{"Not found"}, errorSummaries(resp))
}

func TestUnitSystemControlsDataSource_ReadErrorIsReturned(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetSystemControls(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := configureDS(t, NewSystemControlsDataSource(), agg)

	resp := runDataSourceRead(t, ds, witprocess15Config("Custom.Thing"))
	assert.Equal(t, []string{"Read error"}, errorSummaries(resp))
}

func TestUnitSystemControlsDataSource_RejectsMalformedProcessID(t *testing.T) {
	_, agg := witMock(t)
	ds := configureDS(t, NewSystemControlsDataSource(), agg)

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{
		"process_id":        strCfg("not-a-uuid"),
		"work_item_type_id": strCfg("Custom.Thing"),
	})
	assert.True(t, resp.Diagnostics.HasError())
}

// ── work item type behaviors ─────────────────────────────────────────────────

func TestUnitWorkItemTypeBehaviorsDataSource_ReadsBehaviors(t *testing.T) {
	mock, agg := witMock(t)
	processID := uuid.MustParse(witprocess15ProcessID)
	mock.EXPECT().GetBehaviorsForWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetBehaviorsForWorkItemTypeArgs) (*[]workitemtrackingprocess.WorkItemTypeBehavior, error) {
			require.NotNil(t, args.ProcessId)
			require.NotNil(t, args.WitRefNameForBehaviors)
			assert.Equal(t, processID, *args.ProcessId)
			assert.Equal(t, "Microsoft.VSTS.WorkItemTypes.UserStory", *args.WitRefNameForBehaviors)
			return &[]workitemtrackingprocess.WorkItemTypeBehavior{
				{
					Behavior:  &workitemtrackingprocess.WorkItemBehaviorReference{Id: strPtr("System.RequirementBacklogBehavior"), Url: strPtr("https://x/behaviors/1")},
					IsDefault: boolPtr(true), IsLegacyDefault: boolPtr(false), Url: strPtr("https://x/wit/1"),
				},
				{Behavior: nil},
			}, nil
		},
	)
	ds := configureDS(t, NewWorkItemTypeBehaviorsDataSource(), agg)

	resp := runDataSourceRead(t, ds, witprocess15Config("Microsoft.VSTS.WorkItemTypes.UserStory"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model workItemTypeBehaviorsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, witprocess15ProcessID+"/Microsoft.VSTS.WorkItemTypes.UserStory", model.ID.ValueString())
	require.Len(t, model.Behaviors.Elements(), 2)

	first := model.Behaviors.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "System.RequirementBacklogBehavior", first["behavior_id"].(types.String).ValueString())
	assert.Equal(t, "https://x/behaviors/1", first["behavior_url"].(types.String).ValueString())
	assert.True(t, first["is_default"].(types.Bool).ValueBool())
	assert.False(t, first["is_legacy_default"].(types.Bool).IsNull())
	assert.False(t, first["is_legacy_default"].(types.Bool).ValueBool())
	assert.Equal(t, "https://x/wit/1", first["url"].(types.String).ValueString())

	second := model.Behaviors.Elements()[1].(types.Object).Attributes()
	assert.True(t, second["behavior_id"].(types.String).IsNull(), "an association without a behavior reference is null, not a panic")
}

func TestUnitWorkItemTypeBehaviorsDataSource_NoBehaviorsIsEmptyList(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetBehaviorsForWorkItemType(gomock.Any(), gomock.Any()).Return(&[]workitemtrackingprocess.WorkItemTypeBehavior{}, nil)
	ds := configureDS(t, NewWorkItemTypeBehaviorsDataSource(), agg)

	resp := runDataSourceRead(t, ds, witprocess15Config("Custom.Thing"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model workItemTypeBehaviorsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Behaviors.IsNull())
	assert.Empty(t, model.Behaviors.Elements())
}

func TestUnitWorkItemTypeBehaviorsDataSource_NotFound(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetBehaviorsForWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	ds := configureDS(t, NewWorkItemTypeBehaviorsDataSource(), agg)

	resp := runDataSourceRead(t, ds, witprocess15Config("Custom.Gone"))
	assert.Equal(t, []string{"Not found"}, errorSummaries(resp))
}

func TestUnitWorkItemTypeBehaviorsDataSource_ReadErrorIsReturned(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetBehaviorsForWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := configureDS(t, NewWorkItemTypeBehaviorsDataSource(), agg)

	resp := runDataSourceRead(t, ds, witprocess15Config("Custom.Thing"))
	assert.Equal(t, []string{"Read error"}, errorSummaries(resp))
}
