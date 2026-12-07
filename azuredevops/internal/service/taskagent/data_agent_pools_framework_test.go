//go:build all || data_agent_pools

package taskagent

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// agentPoolsDSConfig is a data source configuration with no filter set.
func agentPoolsDSConfig() agentPoolsDataModel {
	return agentPoolsDataModel{
		ID:           types.StringNull(),
		Name:         types.StringNull(),
		PoolType:     types.StringNull(),
		ActionFilter: types.StringNull(),
		Properties:   types.SetNull(types.StringType),
		IDs:          types.SetNull(types.Int64Type),
		AgentPools:   nil,
	}
}

func agentPoolsDSRead(t *testing.T, mock *azdosdkmocks.MockTaskagentClient, cfg agentPoolsDataModel) (*datasource.ReadResponse, agentPoolsDataModel) {
	t.Helper()
	d := &AgentPoolsDataSource{client: &client.AggregatedClient{TaskAgentClient: mock, Ctx: context.Background()}}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	// The list attribute is computed: a configuration carries it as null.
	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), cfg).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got agentPoolsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func agentPoolsDSStrings(t *testing.T, values ...string) types.Set {
	t.Helper()
	set, diags := types.SetValueFrom(context.Background(), types.StringType, values)
	require.False(t, diags.HasError(), "%v", diags)
	return set
}

func agentPoolsDSInts(t *testing.T, values ...int64) types.Set {
	t.Helper()
	if values == nil {
		values = []int64{} // a nil slice would make a null set, not an empty one
	}
	set, diags := types.SetValueFrom(context.Background(), types.Int64Type, values)
	require.False(t, diags.HasError(), "%v", diags)
	return set
}

func TestUnitAgentPoolsDataSource_ReadReturnsEveryAttribute(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	pool := apiPool(42, "listed")
	pool.AgentCloudId = converter.Int(7)
	pool.TargetSize = converter.Int(3)
	pool.Size = converter.Int(2)
	pool.Options = converter.ToPtr(taskagent.TaskAgentPoolOptionsValues.SingleUseAgents)
	pool.IsHosted = converter.Bool(true)
	pool.Properties = map[string]interface{}{
		"$type":      "System.Collections.Generic.Dictionary`2",
		"System.Foo": map[string]interface{}{"$type": "System.String", "$value": "bar"},
	}
	mock.EXPECT().GetAgentPools(gomock.Any(), taskagent.GetAgentPoolsArgs{}).Return(&[]taskagent.TaskAgentPool{*pool}, nil)

	resp, got := agentPoolsDSRead(t, mock, agentPoolsDSConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.AgentPools, 1)
	item := got.AgentPools[0]
	assert.Equal(t, int64(42), item.ID.ValueInt64())
	assert.Equal(t, "listed", item.Name.ValueString())
	assert.Equal(t, int64(7), item.AgentCloudID.ValueInt64())
	assert.True(t, item.AutoSize.ValueBool())
	assert.Equal(t, "singleUseAgents", item.Options.ValueString())
	assert.Equal(t, "Pool Owner", item.Owner.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "Pool Owner", item.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "2026-07-02T12:41:08Z", item.CreatedOn.ValueString())
	assert.True(t, item.IsHosted.ValueBool())
	assert.False(t, item.IsLegacy.IsNull())
	assert.False(t, item.IsLegacy.ValueBool())
	assert.Equal(t, int64(2), item.Size.ValueInt64())
	assert.Equal(t, int64(3), item.TargetSize.ValueInt64())
	assert.Equal(t, "c7331e41-8ebd-4afb-a765-7929e93c660f", item.Scope.ValueString())
	assert.Equal(t, map[string]string{"System.Foo": "bar"}, agentPoolsDSPropertyMap(t, item.Properties))
}

func agentPoolsDSPropertyMap(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	out := map[string]string{}
	diags := m.ElementsAs(context.Background(), &out, false)
	require.False(t, diags.HasError(), "%v", diags)
	return out
}

func TestUnitAgentPoolsDataSource_ReadPassesFiltersToTheList(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	wantArgs := taskagent.GetAgentPoolsArgs{
		PoolName:     converter.String("build"),
		PoolType:     converter.ToPtr(taskagent.TaskAgentPoolTypeValues.Deployment),
		ActionFilter: converter.ToPtr(taskagent.TaskAgentPoolActionFilterValues.Manage),
		Properties:   &[]string{"System.Foo", "System.Bar"},
	}
	mock.EXPECT().GetAgentPools(gomock.Any(), wantArgs).Return(&[]taskagent.TaskAgentPool{*apiPool(5, "build")}, nil)

	cfg := agentPoolsDSConfig()
	cfg.Name = types.StringValue("build")
	cfg.PoolType = types.StringValue("Deployment") // letter case is not significant
	cfg.ActionFilter = types.StringValue("manage")
	cfg.Properties = agentPoolsDSStrings(t, "System.Foo", "System.Bar")
	resp, got := agentPoolsDSRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.AgentPools, 1)
	// the filters stay in state exactly as configured
	assert.Equal(t, "build", got.Name.ValueString())
	assert.Equal(t, "Deployment", got.PoolType.ValueString())
}

func TestUnitAgentPoolsDataSource_ReadByIDsUsesTheByIDsCall(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	byID := apiPool(1, "one")
	byID.AutoSize = nil // the by-ids call never returns autoSize
	other := apiPool(2, "two")
	other.AutoSize = nil
	mock.EXPECT().GetAgentPoolsByIds(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetAgentPoolsByIdsArgs) (*[]taskagent.TaskAgentPool, error) {
			require.NotNil(t, args.PoolIds)
			assert.ElementsMatch(t, []int{1, 2}, *args.PoolIds)
			require.NotNil(t, args.ActionFilter)
			assert.Equal(t, taskagent.TaskAgentPoolActionFilterValues.Use, *args.ActionFilter)
			return &[]taskagent.TaskAgentPool{*byID, *other}, nil
		},
	)
	// the list is consulted once for the autoSize the by-ids call lacks
	listed := []taskagent.TaskAgentPool{*apiPool(1, "one"), *apiPool(2, "two"), *apiPool(3, "three")}
	listed[1].AutoSize = converter.Bool(false)
	mock.EXPECT().GetAgentPools(gomock.Any(), taskagent.GetAgentPoolsArgs{}).Return(&listed, nil)

	cfg := agentPoolsDSConfig()
	cfg.IDs = agentPoolsDSInts(t, 1, 2)
	cfg.ActionFilter = types.StringValue("use")
	resp, got := agentPoolsDSRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.AgentPools, 2)
	assert.Equal(t, int64(1), got.AgentPools[0].ID.ValueInt64())
	assert.True(t, got.AgentPools[0].AutoSize.ValueBool())
	assert.Equal(t, int64(2), got.AgentPools[1].ID.ValueInt64())
	assert.False(t, got.AgentPools[1].AutoSize.IsNull())
	assert.False(t, got.AgentPools[1].AutoSize.ValueBool())
}

func TestUnitAgentPoolsDataSource_ReadByIDsKeepsAutoSizeNullWhenTheListLacksIt(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	byID := apiPool(1, "one")
	byID.AutoSize = nil
	mock.EXPECT().GetAgentPoolsByIds(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{*byID}, nil)
	mock.EXPECT().GetAgentPools(gomock.Any(), taskagent.GetAgentPoolsArgs{}).Return(&[]taskagent.TaskAgentPool{}, nil)

	cfg := agentPoolsDSConfig()
	cfg.IDs = agentPoolsDSInts(t, 1)
	resp, got := agentPoolsDSRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.AgentPools, 1)
	assert.True(t, got.AgentPools[0].AutoSize.IsNull())
}

func TestUnitAgentPoolsDataSource_ReadByIDsSkipsTheListWhenAutoSizeIsPresent(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetAgentPoolsByIds(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{*apiPool(1, "one")}, nil)

	cfg := agentPoolsDSConfig()
	cfg.IDs = agentPoolsDSInts(t, 1)
	resp, got := agentPoolsDSRead(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, got.AgentPools, 1)
	assert.True(t, got.AgentPools[0].AutoSize.ValueBool())
}

func TestUnitAgentPoolsDataSource_ReadErrorsAreDiagnostics(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	mock.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(nil, errors.New("list boom"))
	resp, _ := agentPoolsDSRead(t, mock, agentPoolsDSConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "list boom")

	ctrl2 := gomock.NewController(t)
	mock2 := azdosdkmocks.NewMockTaskagentClient(ctrl2)
	mock2.EXPECT().GetAgentPoolsByIds(gomock.Any(), gomock.Any()).Return(nil, errors.New("ids boom"))
	cfg := agentPoolsDSConfig()
	cfg.IDs = agentPoolsDSInts(t, 1)
	resp, _ = agentPoolsDSRead(t, mock2, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "ids boom")

	// an autoSize lookup that fails is an error, not a silently null attribute
	ctrl3 := gomock.NewController(t)
	mock3 := azdosdkmocks.NewMockTaskagentClient(ctrl3)
	byID := apiPool(1, "one")
	byID.AutoSize = nil
	mock3.EXPECT().GetAgentPoolsByIds(gomock.Any(), gomock.Any()).Return(&[]taskagent.TaskAgentPool{*byID}, nil)
	mock3.EXPECT().GetAgentPools(gomock.Any(), gomock.Any()).Return(nil, errors.New("autosize boom"))
	resp, _ = agentPoolsDSRead(t, mock3, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "autosize boom")
}

func TestUnitAgentPoolsDataSource_FlattenNilIsEmpty(t *testing.T) {
	items, diags := flattenAgentPoolReferencesFramework(nil)
	require.False(t, diags.HasError())
	assert.NotNil(t, items)
	assert.Empty(t, items)
}

func TestUnitAgentPoolsDataSource_SchemaValidatesFilters(t *testing.T) {
	d := &AgentPoolsDataSource{}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	diags := schemaResp.Schema.ValidateImplementation(context.Background())
	require.False(t, diags.HasError(), "%v", diags)

	for _, name := range []string{"name", "pool_type", "action_filter", "properties", "ids"} {
		a, ok := schemaResp.Schema.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsOptional(), name)
		assert.False(t, a.IsComputed(), "%s is a filter input, not a computed value", name)
	}
}

func agentPoolsDSStringAttr(t *testing.T, name string) schema.StringAttribute {
	t.Helper()
	d := &AgentPoolsDataSource{}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	attr, ok := schemaResp.Schema.Attributes[name].(schema.StringAttribute)
	require.True(t, ok, name)
	return attr
}

func agentPoolsDSStringRejected(t *testing.T, attr schema.StringAttribute, value string) bool {
	t.Helper()
	for _, v := range attr.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("x"), ConfigValue: types.StringValue(value),
		}, resp)
		if resp.Diagnostics.HasError() {
			return true
		}
	}
	return false
}

func TestUnitAgentPoolsDataSource_FilterValidators(t *testing.T) {
	poolType := agentPoolsDSStringAttr(t, "pool_type")
	for _, ok := range []string{"automation", "Automation", "deployment", "DEPLOYMENT"} {
		assert.False(t, agentPoolsDSStringRejected(t, poolType, ok), "pool_type %q", ok)
	}
	for _, bad := range []string{"", "bogus", "hosted"} {
		assert.True(t, agentPoolsDSStringRejected(t, poolType, bad), "pool_type %q", bad)
	}

	action := agentPoolsDSStringAttr(t, "action_filter")
	for _, ok := range []string{"none", "manage", "use"} {
		assert.False(t, agentPoolsDSStringRejected(t, action, ok), "action_filter %q", ok)
	}
	for _, bad := range []string{"", "Manage", "admin"} {
		assert.True(t, agentPoolsDSStringRejected(t, action, bad), "action_filter %q", bad)
	}

	name := agentPoolsDSStringAttr(t, "name")
	assert.False(t, agentPoolsDSStringRejected(t, name, "Default"))
	assert.True(t, agentPoolsDSStringRejected(t, name, "  "))
}

func TestUnitAgentPoolsDataSource_IDsValidators(t *testing.T) {
	d := &AgentPoolsDataSource{}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	ids, ok := schemaResp.Schema.Attributes["ids"].(schema.SetAttribute)
	require.True(t, ok)

	rejected := func(cfg agentPoolsDataModel) bool {
		st := tfsdk.State{Schema: schemaResp.Schema}
		require.False(t, st.Set(context.Background(), cfg).HasError())
		config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}
		for _, v := range ids.Validators {
			resp := &validator.SetResponse{}
			v.ValidateSet(context.Background(), validator.SetRequest{
				Path: path.Root("ids"), PathExpression: path.MatchRoot("ids"), Config: config, ConfigValue: cfg.IDs,
			}, resp)
			if resp.Diagnostics.HasError() {
				return true
			}
		}
		return false
	}
	withIDs := func(values ...int64) agentPoolsDataModel {
		cfg := agentPoolsDSConfig()
		cfg.IDs = agentPoolsDSInts(t, values...)
		return cfg
	}
	assert.False(t, rejected(withIDs(1, 2, 9)))
	assert.True(t, rejected(withIDs()), "an empty id set selects nothing")
	assert.True(t, rejected(withIDs(0)), "pool ids start at 1")
	assert.True(t, rejected(withIDs(-3)))

	for name, mutate := range map[string]func(*agentPoolsDataModel){
		"name":      func(m *agentPoolsDataModel) { m.Name = types.StringValue("Default") },
		"pool_type": func(m *agentPoolsDataModel) { m.PoolType = types.StringValue("automation") },
		"properties": func(m *agentPoolsDataModel) {
			m.Properties = agentPoolsDSStrings(t, "System.Foo")
		},
	} {
		cfg := withIDs(1)
		mutate(&cfg)
		assert.True(t, rejected(cfg), "ids cannot be combined with %s", name)
	}
	// action_filter applies to both calls
	cfg := withIDs(1)
	cfg.ActionFilter = types.StringValue("use")
	assert.False(t, rejected(cfg))
}
