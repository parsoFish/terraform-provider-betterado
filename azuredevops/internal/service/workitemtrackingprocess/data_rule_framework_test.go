//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func ruleDataSourceConfig(ruleID string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"process_id":        strCfg(testProcessID),
		"work_item_type_id": strCfg(ruleTestWitRef),
		"id":                strCfg(ruleID),
	}
}

func TestUnitRuleDataSource_ReadsOneRule(t *testing.T) {
	mock, agg := witMock(t)
	id := uuid.New()
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	mock.EXPECT().GetProcessWorkItemTypeRule(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessWorkItemTypeRuleArgs) (*workitemtrackingprocess.ProcessRule, error) {
			assert.Equal(t, testProcessID, args.ProcessId.String())
			assert.Equal(t, ruleTestWitRef, *args.WitRefName)
			assert.Equal(t, id, *args.RuleId)
			rule := ruleTestAPIRule(id, &custom)
			rule.IsDisabled = boolPtr(true)
			return rule, nil
		},
	)
	ds := configureDS(t, NewRuleDataSource(), agg)

	resp := runDataSourceRead(t, ds, ruleDataSourceConfig(id.String()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model ruleDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, id.String(), model.ID.ValueString())
	assert.Equal(t, testProcessID, model.ProcessID.ValueString())
	assert.Equal(t, ruleTestWitRef, model.WorkItemTypeID.ValueString())
	assert.Equal(t, "rule", model.Name.ValueString())
	assert.False(t, model.IsEnabled.ValueBool(), "isDisabled=true is is_enabled=false")
	assert.Equal(t, "custom", model.CustomizationType.ValueString())
	assert.Equal(t, "https://example.invalid/rules/"+id.String(), model.URL.ValueString())

	require.Len(t, model.Conditions.Elements(), 1)
	cond := model.Conditions.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "when", cond["condition_type"].(types.String).ValueString())
	assert.Equal(t, "System.State", cond["field"].(types.String).ValueString())
	assert.Equal(t, "Active", cond["value"].(types.String).ValueString())
	require.Len(t, model.Actions.Elements(), 1)
	act := model.Actions.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "copyFromCurrentUser", act["action_type"].(types.String).ValueString())
	assert.Equal(t, "System.AssignedTo", act["target_field"].(types.String).ValueString())
	assert.True(t, act["value"].(types.String).IsNull())
}

func TestUnitRuleDataSource_SystemRuleHasNoName(t *testing.T) {
	mock, agg := witMock(t)
	id := uuid.New()
	system := workitemtrackingprocess.CustomizationTypeValues.System
	mock.EXPECT().GetProcessWorkItemTypeRule(gomock.Any(), gomock.Any()).Return(
		&workitemtrackingprocess.ProcessRule{Id: &id, CustomizationType: &system}, nil,
	)
	ds := configureDS(t, NewRuleDataSource(), agg)

	resp := runDataSourceRead(t, ds, ruleDataSourceConfig(id.String()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model ruleDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.True(t, model.Name.IsNull())
	assert.True(t, model.IsEnabled.ValueBool(), "an absent isDisabled means enabled")
	assert.Equal(t, "system", model.CustomizationType.ValueString())
	assert.False(t, model.Conditions.IsNull())
	assert.Empty(t, model.Conditions.Elements())
	assert.Empty(t, model.Actions.Elements())
}

func TestUnitRuleDataSource_Errors(t *testing.T) {
	id := uuid.NewString()
	cases := map[string]struct {
		cfg     map[string]tftypes.Value
		err     error
		summary string
	}{
		"not found":         {ruleDataSourceConfig(id), notFoundErr(), "Not found"},
		"other error":       {ruleDataSourceConfig(id), errors.New("boom"), "Read error"},
		"malformed process": {merge(ruleDataSourceConfig(id), map[string]tftypes.Value{"process_id": strCfg("nope")}), nil, "Invalid process id"},
		"malformed rule id": {ruleDataSourceConfig("nope"), nil, "Invalid rule id"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock, agg := witMock(t)
			if tc.err != nil {
				mock.EXPECT().GetProcessWorkItemTypeRule(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			}
			ds := configureDS(t, NewRuleDataSource(), agg)
			resp := runDataSourceRead(t, ds, tc.cfg)
			assert.Equal(t, []string{tc.summary}, errorSummaries(resp))
		})
	}
}

func TestUnitRuleDataSource_NilRuleIsNotFound(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetProcessWorkItemTypeRule(gomock.Any(), gomock.Any()).Return(nil, nil)
	ds := configureDS(t, NewRuleDataSource(), agg)
	resp := runDataSourceRead(t, ds, ruleDataSourceConfig(uuid.NewString()))
	assert.Equal(t, []string{"Not found"}, errorSummaries(resp))
}

func TestUnitRuleDataSource_NotConfigured(t *testing.T) {
	resp := runDataSourceRead(t, NewRuleDataSource(), ruleDataSourceConfig(uuid.NewString()))
	assert.Equal(t, []string{"Client not configured"}, errorSummaries(resp))
}
