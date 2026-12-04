//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/witprocessfield"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func configureDS(t *testing.T, ds datasource.DataSource, agg *client.AggregatedClient) datasource.DataSource {
	t.Helper()
	var resp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return ds
}

func witMock(t *testing.T) (*azdosdkmocks.MockWorkitemtrackingprocessClient, *client.AggregatedClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	return mock, &client.AggregatedClient{WorkItemTrackingProcessClient: mock}
}

func strCfg(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

func errorSummaries(resp *datasource.ReadResponse) []string {
	out := []string{}
	for _, d := range resp.Diagnostics.Errors() {
		out = append(out, d.Summary())
	}
	return out
}

// ── picklist ─────────────────────────────────────────────────────────────────

const testListID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

func TestUnitListDataSource_ReadsPicklist(t *testing.T) {
	mock, agg := witMock(t)
	id := uuid.MustParse(testListID)
	items := []string{"Red", "Green", "Blue"}
	mock.EXPECT().GetList(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetListArgs) (*workitemtrackingprocess.PickList, error) {
			require.NotNil(t, args.ListId)
			assert.Equal(t, id, *args.ListId)
			return &workitemtrackingprocess.PickList{
				Id: &id, Name: strPtr("colours"), Type: strPtr("String"), IsSuggested: boolPtr(true),
				Items: &items, Url: strPtr("https://x/lists/1"),
			}, nil
		},
	)
	ds := configureDS(t, NewListDataSource(), agg)

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"id": strCfg(testListID)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model listDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, testListID, model.ID.ValueString())
	assert.Equal(t, "colours", model.Name.ValueString())
	assert.Equal(t, "string", model.Type.ValueString(), "type is lower-cased like the list resource")
	assert.True(t, model.IsSuggested.ValueBool())
	assert.Equal(t, "https://x/lists/1", model.URL.ValueString())
	var got []string
	require.False(t, model.Items.ElementsAs(context.Background(), &got, false).HasError())
	assert.Equal(t, items, got, "items keep the service order")
}

func TestUnitListDataSource_NoItemsIsEmptyList(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetList(gomock.Any(), gomock.Any()).Return(&workitemtrackingprocess.PickList{Name: strPtr("empty")}, nil)
	ds := configureDS(t, NewListDataSource(), agg)

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"id": strCfg(testListID)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model listDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Items.IsNull())
	assert.Empty(t, model.Items.Elements())
}

func TestUnitListDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		cfg     string
		err     error
		summary string
	}{
		"not found":    {testListID, notFoundErr(), "Not found"},
		"other error":  {testListID, errors.New("boom"), "Read error"},
		"malformed id": {"nope", nil, "Invalid picklist id"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock, agg := witMock(t)
			if tc.err != nil {
				mock.EXPECT().GetList(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			}
			ds := configureDS(t, NewListDataSource(), agg)
			resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"id": strCfg(tc.cfg)})
			assert.Equal(t, []string{tc.summary}, errorSummaries(resp))
		})
	}
}

// ── picklists ────────────────────────────────────────────────────────────────

func TestUnitListsDataSource_ReadsMetadata(t *testing.T) {
	mock, agg := witMock(t)
	id1, id2 := uuid.New(), uuid.New()
	mock.EXPECT().GetListsMetadata(gomock.Any(), gomock.Any()).Return(&[]workitemtrackingprocess.PickListMetadata{
		{Id: &id1, Name: strPtr("a"), Type: strPtr("String"), IsSuggested: boolPtr(false), Url: strPtr("u1")},
		{Id: &id2, Name: strPtr("b"), Type: strPtr("Integer"), IsSuggested: boolPtr(true), Url: strPtr("u2")},
	}, nil)
	ds := configureDS(t, NewListsDataSource(), agg)

	resp := runDataSourceRead(t, ds, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model listsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, listsDataSourceID, model.ID.ValueString())
	require.Len(t, model.Lists.Elements(), 2)
	second := model.Lists.Elements()[1].(types.Object).Attributes()
	assert.Equal(t, id2.String(), second["id"].(types.String).ValueString())
	assert.Equal(t, "integer", second["type"].(types.String).ValueString(), "type is lower-cased like the list resource")
	assert.True(t, second["is_suggested"].(types.Bool).ValueBool())
}

func TestUnitListsDataSource_NoListsIsKnownEmptyList(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetListsMetadata(gomock.Any(), gomock.Any()).Return(&[]workitemtrackingprocess.PickListMetadata{}, nil)
	ds := configureDS(t, NewListsDataSource(), agg)

	resp := runDataSourceRead(t, ds, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model listsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Lists.IsNull())
	assert.Empty(t, model.Lists.Elements())
}

func TestUnitListsDataSource_ReadError(t *testing.T) {
	mock, agg := witMock(t)
	mock.EXPECT().GetListsMetadata(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := configureDS(t, NewListsDataSource(), agg)
	resp := runDataSourceRead(t, ds, nil)
	assert.Equal(t, []string{"Read error"}, errorSummaries(resp))
}

// ── rules ────────────────────────────────────────────────────────────────────

const (
	testWitRef = "Custom.Thing"
)

func TestUnitRulesDataSource_FlattensSystemAndCustomRules(t *testing.T) {
	mock, agg := witMock(t)
	ruleA, ruleB := uuid.New(), uuid.New()
	system := workitemtrackingprocess.CustomizationTypeValues.System
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	whenNotChanged := workitemtrackingprocess.RuleConditionTypeValues.WhenNotChanged
	makeReadOnly := workitemtrackingprocess.RuleActionTypeValues.MakeReadOnly
	mock.EXPECT().GetProcessWorkItemTypeRules(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessWorkItemTypeRulesArgs) (*[]workitemtrackingprocess.ProcessRule, error) {
			assert.Equal(t, testProcessID, args.ProcessId.String())
			assert.Equal(t, testWitRef, *args.WitRefName)
			return &[]workitemtrackingprocess.ProcessRule{
				{
					Id: &ruleA, CustomizationType: &system, Url: strPtr("u/a"), IsDisabled: boolPtr(false),
					Conditions: &[]workitemtrackingprocess.RuleCondition{{ConditionType: &whenNotChanged, Field: strPtr("System.State")}},
					Actions:    &[]workitemtrackingprocess.RuleAction{{ActionType: &makeReadOnly, TargetField: strPtr("System.Reason")}},
				},
				{Id: &ruleB, CustomizationType: &custom, Name: strPtr("mine"), IsDisabled: boolPtr(true)},
			}, nil
		},
	)
	ds := configureDS(t, NewRulesDataSource(), agg)

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(testProcessID), "work_item_type_id": strCfg(testWitRef)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model rulesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, testProcessID+"/"+testWitRef, model.ID.ValueString())
	require.Len(t, model.Rules.Elements(), 2)

	first := model.Rules.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, ruleA.String(), first["id"].(types.String).ValueString())
	assert.True(t, first["name"].(types.String).IsNull(), "system rules have no name")
	assert.True(t, first["is_enabled"].(types.Bool).ValueBool())
	assert.Equal(t, "system", first["customization_type"].(types.String).ValueString())
	conds := first["conditions"].(types.List).Elements()
	require.Len(t, conds, 1)
	cond := conds[0].(types.Object).Attributes()
	assert.Equal(t, "whenNotChanged", cond["condition_type"].(types.String).ValueString())
	assert.Equal(t, "System.State", cond["field"].(types.String).ValueString())
	assert.True(t, cond["value"].(types.String).IsNull())
	acts := first["actions"].(types.List).Elements()
	require.Len(t, acts, 1)
	assert.Equal(t, "System.Reason", acts[0].(types.Object).Attributes()["target_field"].(types.String).ValueString())

	second := model.Rules.Elements()[1].(types.Object).Attributes()
	assert.Equal(t, "mine", second["name"].(types.String).ValueString())
	assert.False(t, second["is_enabled"].(types.Bool).ValueBool())
	assert.False(t, second["conditions"].(types.List).IsNull(), "no conditions is an empty list, not null")
	assert.Empty(t, second["conditions"].(types.List).Elements())
	assert.Empty(t, second["actions"].(types.List).Elements())
}

func TestUnitRulesDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		process string
		err     error
		summary string
	}{
		"not found":         {testProcessID, notFoundErr(), "Not found"},
		"other error":       {testProcessID, errors.New("boom"), "Read error"},
		"malformed process": {"nope", nil, "Invalid process id"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock, agg := witMock(t)
			if tc.err != nil {
				mock.EXPECT().GetProcessWorkItemTypeRules(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			}
			ds := configureDS(t, NewRulesDataSource(), agg)
			resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(tc.process), "work_item_type_id": strCfg(testWitRef)})
			assert.Equal(t, []string{tc.summary}, errorSummaries(resp))
		})
	}
}

// ── states ───────────────────────────────────────────────────────────────────

func TestUnitStatesDataSource_FlattensStates(t *testing.T) {
	mock, agg := witMock(t)
	idA, idB := uuid.New(), uuid.New()
	system := workitemtrackingprocess.CustomizationTypeValues.System
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	mock.EXPECT().GetStateDefinitions(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetStateDefinitionsArgs) (*[]workitemtrackingprocess.WorkItemStateResultModel, error) {
			assert.Equal(t, testProcessID, args.ProcessId.String())
			assert.Equal(t, testWitRef, *args.WitRefName)
			return &[]workitemtrackingprocess.WorkItemStateResultModel{
				{Id: &idA, Name: strPtr("New"), Color: strPtr("b2b2b2"), StateCategory: strPtr("Proposed"), Order: intPtr(1), CustomizationType: &system, Url: strPtr("u/a")},
				{Id: &idB, Name: strPtr("Ready"), Color: strPtr("#5688E0"), StateCategory: strPtr("InProgress"), Order: intPtr(2), Hidden: boolPtr(true), CustomizationType: &custom},
			}, nil
		},
	)
	ds := configureDS(t, NewStatesDataSource(), agg)

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(testProcessID), "work_item_type_id": strCfg(testWitRef)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model statesDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, testProcessID+"/"+testWitRef, model.ID.ValueString())
	require.Len(t, model.States.Elements(), 2)
	first := model.States.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "New", first["name"].(types.String).ValueString())
	assert.Equal(t, "#b2b2b2", first["color"].(types.String).ValueString(), "color carries the leading # like the state resource")
	assert.Equal(t, int64(1), first["order"].(types.Int64).ValueInt64())
	assert.False(t, first["hidden"].(types.Bool).ValueBool(), "an absent hidden means visible")
	assert.Equal(t, "system", first["customization_type"].(types.String).ValueString())
	second := model.States.Elements()[1].(types.Object).Attributes()
	assert.Equal(t, "#5688E0", second["color"].(types.String).ValueString())
	assert.True(t, second["hidden"].(types.Bool).ValueBool())
	assert.True(t, second["url"].(types.String).IsNull())
}

func TestUnitStatesDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		process string
		err     error
		summary string
	}{
		"not found":         {testProcessID, notFoundErr(), "Not found"},
		"other error":       {testProcessID, errors.New("boom"), "Read error"},
		"malformed process": {"nope", nil, "Invalid process id"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			mock, agg := witMock(t)
			if tc.err != nil {
				mock.EXPECT().GetStateDefinitions(gomock.Any(), gomock.Any()).Return(nil, tc.err)
			}
			ds := configureDS(t, NewStatesDataSource(), agg)
			resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(tc.process), "work_item_type_id": strCfg(testWitRef)})
			assert.Equal(t, []string{tc.summary}, errorSummaries(resp))
		})
	}
}

// ── process field ────────────────────────────────────────────────────────────

type fakeFieldClient struct {
	field *workitemtrackingprocess.FieldModel
	err   error
	seen  *witprocessfield.GetProcessFieldArgs
}

func (f *fakeFieldClient) ListProcessFields(context.Context, *witprocessfield.ListProcessFieldsArgs) (*[]workitemtrackingprocess.FieldModel, error) {
	return nil, errors.New("not used")
}

func (f *fakeFieldClient) GetProcessField(_ context.Context, args *witprocessfield.GetProcessFieldArgs) (*workitemtrackingprocess.FieldModel, error) {
	f.seen = args
	return f.field, f.err
}

func TestUnitProcessFieldDataSource_ReadsField(t *testing.T) {
	typ := workitemtrackingprocess.FieldTypeValues.String
	fake := &fakeFieldClient{field: &workitemtrackingprocess.FieldModel{
		Id: strPtr("System.Title"), Name: strPtr("Title"), Type: &typ, Description: strPtr("Stories affected"),
		IsIdentity: boolPtr(false), IsLocked: boolPtr(true), Url: strPtr("u/title"),
	}}
	ds := configureDS(t, NewProcessFieldDataSource(), &client.AggregatedClient{WitProcessFieldClient: fake})

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(testProcessID), "reference_name": strCfg("system.title")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, fake.seen)
	assert.Equal(t, testProcessID, fake.seen.ProcessId.String())
	assert.Equal(t, "system.title", *fake.seen.FieldRefName)

	var model processFieldDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "system.title", model.ReferenceName.ValueString(), "a configured value must not be rewritten")
	assert.Equal(t, testProcessID+"/system.title", model.ID.ValueString())
	assert.Equal(t, "Title", model.Name.ValueString())
	assert.Equal(t, "string", model.Type.ValueString())
	assert.Equal(t, "Stories affected", model.Description.ValueString())
	assert.False(t, model.IsIdentity.ValueBool())
	assert.True(t, model.IsLocked.ValueBool())
}

func TestUnitProcessFieldDataSource_NullDescriptionStaysNull(t *testing.T) {
	typ := workitemtrackingprocess.FieldTypeValues.Integer
	fake := &fakeFieldClient{field: &workitemtrackingprocess.FieldModel{Id: strPtr("System.Id"), Name: strPtr("Id"), Type: &typ}}
	ds := configureDS(t, NewProcessFieldDataSource(), &client.AggregatedClient{WitProcessFieldClient: fake})
	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(testProcessID), "reference_name": strCfg("System.Id")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model processFieldDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.True(t, model.Description.IsNull())
	assert.True(t, model.IsLocked.IsNull())
}

func TestUnitProcessFieldDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		process string
		err     error
		summary string
	}{
		"field not found":   {testProcessID, witprocessfield.ErrFieldNotFound, "Not found"},
		"process not found": {testProcessID, notFoundErr(), "Not found"},
		"other error":       {testProcessID, errors.New("boom"), "Read error"},
		"malformed process": {"nope", nil, "Invalid process id"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ds := configureDS(t, NewProcessFieldDataSource(), &client.AggregatedClient{WitProcessFieldClient: &fakeFieldClient{err: tc.err}})
			resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(tc.process), "reference_name": strCfg("System.Title")})
			assert.Equal(t, []string{tc.summary}, errorSummaries(resp))
		})
	}
}
