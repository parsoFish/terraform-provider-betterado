//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocesstemplate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// behaviorsDSFakeTemplateClient is the processAdmin client the behaviors data
// source reads; only GetBehaviors is served.
type behaviorsDSFakeTemplateClient struct {
	workitemtrackingprocesstemplate.Client
	behaviors *[]workitemtrackingprocesstemplate.AdminBehavior
	err       error
	seen      *workitemtrackingprocesstemplate.GetBehaviorsArgs
}

func (f *behaviorsDSFakeTemplateClient) GetBehaviors(_ context.Context, args workitemtrackingprocesstemplate.GetBehaviorsArgs) (*[]workitemtrackingprocesstemplate.AdminBehavior, error) {
	f.seen = &args
	return f.behaviors, f.err
}

func behaviorsDSRead(t *testing.T, agg *client.AggregatedClient, process string) (*behaviorsDataSourceModel, []string) {
	t.Helper()
	ds := configureDS(t, NewBehaviorsDataSource(), agg)
	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(process)})
	if resp.Diagnostics.HasError() {
		return nil, errorSummaries(resp)
	}
	var model behaviorsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	return &model, nil
}

func TestUnitBehaviorsDataSource_MergesProcessAndAdminShapes(t *testing.T) {
	mock, agg := witMock(t)
	system := workitemtrackingprocess.CustomizationTypeValues.System
	inherited := workitemtrackingprocess.CustomizationTypeValues.Inherited
	mock.EXPECT().GetProcessBehaviors(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessBehaviorsArgs) (*[]workitemtrackingprocess.ProcessBehavior, error) {
			assert.Equal(t, testProcessID, args.ProcessId.String())
			return &[]workitemtrackingprocess.ProcessBehavior{
				{
					Name: strPtr("Stories"), ReferenceName: strPtr("System.RequirementBacklogBehavior"), Color: strPtr("0098C7"),
					Rank: intPtr(20), Description: strPtr("Requirement level"), Customization: &inherited,
					Inherits: &workitemtrackingprocess.ProcessBehaviorReference{BehaviorRefName: strPtr("System.OrderedBehavior")},
					Url:      strPtr("u/stories"),
				},
				{Name: strPtr("Ordered"), ReferenceName: strPtr("System.OrderedBehavior"), Rank: intPtr(0), Customization: &system},
			}, nil
		},
	)
	fake := &behaviorsDSFakeTemplateClient{behaviors: &[]workitemtrackingprocesstemplate.AdminBehavior{
		{
			Id: strPtr("System.RequirementBacklogBehavior"), Name: strPtr("Stories"), Abstract: boolPtr(false), Overriden: boolPtr(true),
			Custom: boolPtr(false), Icon: strPtr("icon_stories"), Inherits: strPtr("System.OrderedBehavior"),
			Fields: &[]workitemtrackingprocesstemplate.AdminBehaviorField{
				{BehaviorFieldId: strPtr("Order"), Id: strPtr("Microsoft.VSTS.Common.StackRank"), Name: strPtr("Stack Rank")},
				{BehaviorFieldId: strPtr("Effort"), Id: strPtr("Microsoft.VSTS.Scheduling.StoryPoints"), Name: strPtr("Story Points")},
			},
		},
		{Id: strPtr("System.OrderedBehavior"), Name: strPtr("Ordered"), Abstract: boolPtr(true), Overriden: boolPtr(false), Custom: boolPtr(false)},
	}}
	agg.WitProcessTemplateClient = fake

	model, errs := behaviorsDSRead(t, agg, testProcessID)
	require.Empty(t, errs)
	require.NotNil(t, fake.seen)
	assert.Equal(t, testProcessID, fake.seen.ProcessId.String())
	assert.Equal(t, testProcessID, model.ID.ValueString())
	require.Len(t, model.Behaviors.Elements(), 2)

	stories := model.Behaviors.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "System.RequirementBacklogBehavior", stories["reference_name"].(types.String).ValueString())
	assert.Equal(t, "Stories", stories["name"].(types.String).ValueString())
	assert.Equal(t, "0098C7", stories["color"].(types.String).ValueString())
	assert.Equal(t, int64(20), stories["rank"].(types.Int64).ValueInt64())
	assert.Equal(t, "inherited", stories["customization"].(types.String).ValueString())
	assert.Equal(t, "System.OrderedBehavior", stories["inherits"].(types.String).ValueString())
	assert.Equal(t, "u/stories", stories["url"].(types.String).ValueString())
	assert.False(t, stories["abstract"].(types.Bool).ValueBool())
	assert.True(t, stories["overridden"].(types.Bool).ValueBool())
	assert.False(t, stories["custom"].(types.Bool).ValueBool())
	assert.Equal(t, "icon_stories", stories["icon"].(types.String).ValueString())
	fields := stories["fields"].(types.List).Elements()
	require.Len(t, fields, 2)
	first := fields[0].(types.Object).Attributes()
	assert.Equal(t, "Order", first["behavior_field_id"].(types.String).ValueString())
	assert.Equal(t, "Microsoft.VSTS.Common.StackRank", first["field_id"].(types.String).ValueString())
	assert.Equal(t, "Stack Rank", first["name"].(types.String).ValueString())

	ordered := model.Behaviors.Elements()[1].(types.Object).Attributes()
	assert.True(t, ordered["abstract"].(types.Bool).ValueBool())
	assert.True(t, ordered["color"].(types.String).IsNull(), "no color is null")
	assert.True(t, ordered["inherits"].(types.String).IsNull(), "no parent is null")
	assert.True(t, ordered["icon"].(types.String).IsNull(), "no icon is null")
	assert.Empty(t, ordered["fields"].(types.List).Elements())
}

func TestUnitBehaviorsDataSource_AdminOnlyBehaviorIsAppended(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetProcessBehaviors(gomock.Any(), gomock.Any()).Return(&[]workitemtrackingprocess.ProcessBehavior{}, nil)
	agg.WitProcessTemplateClient = &behaviorsDSFakeTemplateClient{behaviors: &[]workitemtrackingprocesstemplate.AdminBehavior{
		{Id: strPtr("Custom.Only"), Name: strPtr("Only"), Custom: boolPtr(true), Rank: intPtr(5)},
	}}

	model, errs := behaviorsDSRead(t, agg, testProcessID)
	require.Empty(t, errs)
	require.Len(t, model.Behaviors.Elements(), 1)
	only := model.Behaviors.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "Custom.Only", only["reference_name"].(types.String).ValueString())
	assert.True(t, only["custom"].(types.Bool).ValueBool())
	assert.Equal(t, int64(5), only["rank"].(types.Int64).ValueInt64())
	assert.True(t, only["customization"].(types.String).IsNull())
	assert.True(t, only["url"].(types.String).IsNull())
}

func TestUnitBehaviorsDataSource_EmptyProcess(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetProcessBehaviors(gomock.Any(), gomock.Any()).Return(nil, nil)
	agg.WitProcessTemplateClient = &behaviorsDSFakeTemplateClient{}

	model, errs := behaviorsDSRead(t, agg, testProcessID)
	require.Empty(t, errs)
	assert.False(t, model.Behaviors.IsNull(), "an empty list, not null")
	assert.Empty(t, model.Behaviors.Elements())
}

func TestUnitBehaviorsDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		process     string
		processErr  error
		adminErr    error
		callProcess bool
		callAdmin   bool
		summary     string
	}{
		"process list not found": {testProcessID, notFoundErr(), nil, true, false, "Not found"},
		"process list error":     {testProcessID, errors.New("boom"), nil, true, false, "Read error"},
		"admin list not found":   {testProcessID, nil, notFoundErr(), true, true, "Not found"},
		"admin list error":       {testProcessID, nil, errors.New("boom"), true, true, "Read error"},
		"malformed process":      {"nope", nil, nil, false, false, "Invalid process id"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock, agg := witMock(t)
			if tc.callProcess {
				if tc.processErr != nil {
					mock.EXPECT().GetProcessBehaviors(gomock.Any(), gomock.Any()).Return(nil, tc.processErr)
				} else {
					mock.EXPECT().GetProcessBehaviors(gomock.Any(), gomock.Any()).Return(&[]workitemtrackingprocess.ProcessBehavior{}, nil)
				}
			}
			fake := &behaviorsDSFakeTemplateClient{err: tc.adminErr}
			agg.WitProcessTemplateClient = fake
			_, errs := behaviorsDSRead(t, agg, tc.process)
			assert.Equal(t, []string{tc.summary}, errs)
			assert.Equal(t, tc.callAdmin, fake.seen != nil, "the admin route is read only after the process list succeeded")
		})
	}
}
