//go:build all || testplan

package testplan

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// testSuiteEntryOrderFastPoll makes the polling loops finish in milliseconds.
func testSuiteEntryOrderFastPoll(t *testing.T) {
	t.Helper()
	interval, timeout := testSuiteEntryOrderPollInterval, testSuiteEntryOrderPollTimeout
	testSuiteEntryOrderPollInterval, testSuiteEntryOrderPollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { testSuiteEntryOrderPollInterval, testSuiteEntryOrderPollTimeout = interval, timeout })
}

func testSuiteEntryOrderSchema(t *testing.T, r resource.Resource) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func testSuiteEntryOrderModelOf(project, suite string, entries ...testSuiteEntryOrderEntry) testSuiteEntryOrderModel {
	return testSuiteEntryOrderModel{
		ProjectID: types.StringValue(project),
		SuiteID:   types.StringValue(suite),
		Entries:   testSuiteEntryOrderList(entries),
	}
}

func testSuiteEntryOrderPlan(t *testing.T, r resource.Resource, m testSuiteEntryOrderModel) tfsdk.Plan {
	t.Helper()
	s := testSuiteEntryOrderSchema(t, r).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func testSuiteEntryOrderState(t *testing.T, r resource.Resource, m *testSuiteEntryOrderModel) tfsdk.State {
	t.Helper()
	s := testSuiteEntryOrderSchema(t, r).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	if m != nil {
		require.False(t, st.Set(context.Background(), m).HasError())
	}
	return st
}

func testSuiteEntryOrderAPI(entries ...testSuiteEntryOrderEntry) *[]testplan.SuiteEntry {
	out := make([]testplan.SuiteEntry, len(entries))
	for i, e := range entries {
		id, typ, seq := e.ID, e.Type, i+1
		out[i] = testplan.SuiteEntry{Id: &id, SuiteEntryType: &typ, SequenceNumber: &seq}
	}
	return &out
}

var (
	testSuiteEntryOrderCase1 = testSuiteEntryOrderEntry{ID: 8, Type: "testCase"}
	testSuiteEntryOrderCase2 = testSuiteEntryOrderEntry{ID: 9, Type: "testCase"}
	testSuiteEntryOrderSub   = testSuiteEntryOrderEntry{ID: 3, Type: "suite"}
)

// testSuiteEntryOrderInitPrivate gives a response the private state the framework would hand a
// resource. The type is internal to the framework, so it is built by reflection.
func testSuiteEntryOrderInitPrivate(response any) {
	field := reflect.ValueOf(response).Elem().FieldByName("Private")
	field.Set(reflect.New(field.Type().Elem()))
}

func testSuiteEntryOrderCreate(t *testing.T, tp *azdosdkmocks.MockTestplanClient, m testSuiteEntryOrderModel) (*resource.CreateResponse, testSuiteEntryOrderModel) {
	t.Helper()
	r := &TestSuiteEntryOrderResource{client: &client.AggregatedClient{TestPlanClient: tp, Ctx: context.Background()}}
	resp := &resource.CreateResponse{State: testSuiteEntryOrderState(t, r, nil)}
	testSuiteEntryOrderInitPrivate(resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: testSuiteEntryOrderPlan(t, r, m)}, resp)
	var got testSuiteEntryOrderModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitTestSuiteEntryOrder_Schema(t *testing.T) {
	r := NewTestSuiteEntryOrderResource()
	meta := resource.MetadataResponse{}
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_test_suite_entry_order", meta.TypeName)
	s := testSuiteEntryOrderSchema(t, r).Schema
	for _, a := range []string{"id", "project_id", "suite_id", "entries"} {
		_, ok := s.Attributes[a]
		assert.True(t, ok, a)
	}
}

func TestUnitTestSuiteEntryOrder_CreateReordersWithTheServiceNumbers(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	project, suiteID := "Fabrikam", 10
	// The suite lists case 8, case 9, suite 3; the wanted order is suite 3, case 9, case 8.
	tp.EXPECT().GetSuiteEntries(gomock.Any(), testplan.GetSuiteEntriesArgs{Project: &project, SuiteId: &suiteID}).
		Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderCase2, testSuiteEntryOrderSub), nil)
	var sent []testplan.SuiteEntryUpdateParams
	tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args testplan.ReorderSuiteEntriesArgs) (*[]testplan.SuiteEntry, error) {
		sent = *args.SuiteEntries
		assert.Equal(t, project, *args.Project)
		assert.Equal(t, suiteID, *args.SuiteId)
		return testSuiteEntryOrderAPI(testSuiteEntryOrderSub, testSuiteEntryOrderCase2, testSuiteEntryOrderCase1), nil
	})

	resp, got := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf(project, "10", testSuiteEntryOrderSub, testSuiteEntryOrderCase2, testSuiteEntryOrderCase1))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, sent, 3)
	assert.Equal(t, []int{3, 9, 8}, []int{*sent[0].Id, *sent[1].Id, *sent[2].Id})
	assert.Equal(t, []int{1, 2, 3}, []int{*sent[0].SequenceNumber, *sent[1].SequenceNumber, *sent[2].SequenceNumber})
	assert.Equal(t, testplan.SuiteEntryTypes("suite"), *sent[0].SuiteEntryType)
	assert.Equal(t, "Fabrikam/10", got.ID.ValueString())
	want, err := testSuiteEntryOrderWanted(context.Background(), got.Entries)
	require.NoError(t, err)
	assert.Equal(t, []testSuiteEntryOrderEntry{testSuiteEntryOrderSub, testSuiteEntryOrderCase2, testSuiteEntryOrderCase1}, want)
}

func TestUnitTestSuiteEntryOrder_UpdateParamsKeepTheServiceNumberBase(t *testing.T) {
	// The service numbers its entries 10, 20, 30: the new order reuses those numbers.
	current := []testplan.SuiteEntry{
		{Id: converter.Int(8), SequenceNumber: converter.Int(30)},
		{Id: converter.Int(9), SequenceNumber: converter.Int(10)},
		{Id: converter.Int(3), SequenceNumber: converter.Int(20)},
	}
	params := testSuiteEntryOrderUpdateParams([]testSuiteEntryOrderEntry{testSuiteEntryOrderCase1, testSuiteEntryOrderCase2, testSuiteEntryOrderSub}, &current)
	require.Len(t, params, 3)
	assert.Equal(t, []int{10, 20, 30}, []int{*params[0].SequenceNumber, *params[1].SequenceNumber, *params[2].SequenceNumber})
}

func TestUnitTestSuiteEntryOrder_CreateWaitsForAnEntryTheServiceDoesNotListYet(t *testing.T) {
	testSuiteEntryOrderFastPoll(t)
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	gomock.InOrder(
		// First read: the new test case 9 is not listed yet.
		tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1), nil),
		tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderCase2), nil),
		tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase2, testSuiteEntryOrderCase1), nil),
	)
	resp, _ := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase2, testSuiteEntryOrderCase1))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestUnitTestSuiteEntryOrder_CreatePollsWhenTheReorderAnswerIsStale(t *testing.T) {
	testSuiteEntryOrderFastPoll(t)
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	old := testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderCase2)
	gomock.InOrder(
		tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(old, nil),
		// The write answers with the old order, the first read after it still shows the old
		// order, the second shows the new one.
		tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).Return(old, nil),
		tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(old, nil),
		tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase2, testSuiteEntryOrderCase1), nil),
	)
	resp, got := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase2, testSuiteEntryOrderCase1))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	want, err := testSuiteEntryOrderWanted(context.Background(), got.Entries)
	require.NoError(t, err)
	assert.Equal(t, []testSuiteEntryOrderEntry{testSuiteEntryOrderCase2, testSuiteEntryOrderCase1}, want)
}

func TestUnitTestSuiteEntryOrder_CreateTimesOutWhenTheOrderNeverShows(t *testing.T) {
	testSuiteEntryOrderFastPoll(t)
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	old := testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderCase2)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(old, nil).AnyTimes()
	tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).Return(old, nil)
	resp, _ := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase2, testSuiteEntryOrderCase1))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestUnitTestSuiteEntryOrder_CreateTimesOutWhenAnEntryNeverAppears(t *testing.T) {
	testSuiteEntryOrderFastPoll(t)
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1), nil).AnyTimes()
	resp, _ := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase2, testSuiteEntryOrderCase1))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestUnitTestSuiteEntryOrder_CreateRefusesAListThatLeavesAnEntryOut(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderCase2), nil)
	// No ReorderSuiteEntries call is expected.
	resp, _ := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "testCase 9")
}

func TestUnitTestSuiteEntryOrder_CreateSurfacesAWriteError(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1), nil)
	tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).Return(nil, errors.New("conflict"))
	resp, _ := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "conflict")
}

func TestUnitTestSuiteEntryOrder_CreateSurfacesAReadError(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))
	resp, _ := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "denied")
}

func testSuiteEntryOrderRead(t *testing.T, tp *azdosdkmocks.MockTestplanClient, m testSuiteEntryOrderModel) (*resource.ReadResponse, testSuiteEntryOrderModel) {
	t.Helper()
	r := &TestSuiteEntryOrderResource{client: &client.AggregatedClient{TestPlanClient: tp, Ctx: context.Background()}}
	st := testSuiteEntryOrderState(t, r, &m)
	resp := &resource.ReadResponse{State: st}
	r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	var got testSuiteEntryOrderModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitTestSuiteEntryOrder_ReadReportsTheServiceOrder(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	// Returned out of order: the sequence numbers decide.
	entries := testSuiteEntryOrderAPI(testSuiteEntryOrderCase2, testSuiteEntryOrderSub, testSuiteEntryOrderCase1)
	(*entries)[0], (*entries)[2] = (*entries)[2], (*entries)[0]
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(entries, nil)

	m := testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1)
	m.ID = types.StringValue("Fabrikam/10")
	resp, got := testSuiteEntryOrderRead(t, tp, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	want, err := testSuiteEntryOrderWanted(context.Background(), got.Entries)
	require.NoError(t, err)
	assert.Equal(t, []testSuiteEntryOrderEntry{testSuiteEntryOrderCase2, testSuiteEntryOrderSub, testSuiteEntryOrderCase1}, want)
}

func TestUnitTestSuiteEntryOrder_ReadRemovesAResourceWhoseSuiteIsGone(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
	m := testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1)
	m.ID = types.StringValue("Fabrikam/10")
	resp, _ := testSuiteEntryOrderRead(t, tp, m)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 must remove the resource from state")
}

func TestUnitTestSuiteEntryOrder_ReadReturnsOtherErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
	m := testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1)
	m.ID = types.StringValue("Fabrikam/10")
	resp, _ := testSuiteEntryOrderRead(t, tp, m)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitTestSuiteEntryOrder_ValidateConfig(t *testing.T) {
	r := &TestSuiteEntryOrderResource{}
	s := testSuiteEntryOrderSchema(t, r).Schema
	validate := func(m testSuiteEntryOrderModel) bool {
		raw := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
		require.False(t, raw.Set(context.Background(), &m).HasError())
		resp := &resource.ValidateConfigResponse{}
		r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: raw.Raw}}, resp)
		return resp.Diagnostics.HasError()
	}

	assert.False(t, validate(testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1, testSuiteEntryOrderSub)))
	assert.True(t, validate(testSuiteEntryOrderModelOf("Fabrikam", "abc", testSuiteEntryOrderCase1)), "suite_id must be numeric")
	assert.True(t, validate(testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1, testSuiteEntryOrderCase1)), "a repeated entry is refused")
	// The same id as a test case and as a suite are two different entries.
	assert.False(t, validate(testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderEntry{ID: 5, Type: "testCase"}, testSuiteEntryOrderEntry{ID: 5, Type: "suite"})))
	assert.True(t, validate(testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderEntry{ID: 0, Type: "testCase"})), "ids are positive")
}

func TestUnitTestSuiteEntryOrder_DeleteLeavesTheSuiteAlone(t *testing.T) {
	// No mock is configured: any API call would fail the test.
	r := &TestSuiteEntryOrderResource{client: &client.AggregatedClient{Ctx: context.Background()}}
	m := testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1)
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: testSuiteEntryOrderState(t, r, &m)}, resp)
	assert.False(t, resp.Diagnostics.HasError())
}

func TestUnitTestSuiteEntryOrder_ImportState(t *testing.T) {
	r := &TestSuiteEntryOrderResource{}
	run := func(id string) (*resource.ImportStateResponse, testSuiteEntryOrderModel) {
		resp := &resource.ImportStateResponse{State: testSuiteEntryOrderState(t, r, nil)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		var got testSuiteEntryOrderModel
		if !resp.Diagnostics.HasError() {
			// entries stays null until Read: read the attributes one by one.
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("project_id"), &got.ProjectID).HasError())
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("suite_id"), &got.SuiteID).HasError())
		}
		return resp, got
	}
	resp, got := run("Fabrikam/10")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Fabrikam", got.ProjectID.ValueString())
	assert.Equal(t, "10", got.SuiteID.ValueString())

	for _, bad := range []string{"", "Fabrikam", "Fabrikam/x", "/10", "a/b/c"} {
		resp, _ := run(bad)
		assert.True(t, resp.Diagnostics.HasError(), "%q must be refused", bad)
	}
}

func TestUnitTestSuiteEntryOrder_EntryTypeValidatorRejectsAnUnknownType(t *testing.T) {
	s := testSuiteEntryOrderSchema(t, NewTestSuiteEntryOrderResource()).Schema
	entries, ok := s.Attributes["entries"].(schema.ListNestedAttribute)
	require.True(t, ok)
	entryType, ok := entries.NestedObject.Attributes["entry_type"].(schema.StringAttribute)
	require.True(t, ok)
	check := func(value string) bool {
		resp := &validator.StringResponse{}
		for _, v := range entryType.Validators {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, check("testCase"))
	assert.False(t, check("suite"))
	assert.True(t, check("TestCase"))
	assert.True(t, check(""))
	assert.True(t, check("plan"))
}
