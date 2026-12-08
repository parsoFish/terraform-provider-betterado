//go:build all || testplan

package testplan

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// The reorder was accepted but the service never shows the new order: the resource is still
// tracked (tainted), with the order the suite had recorded.
func TestUnitTestSuiteEntryOrder_CreateRecordsThePriorOrderAndKeepsStateWhenTheReadBackFails(t *testing.T) {
	testSuiteEntryOrderFastPoll(t)
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	old := testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderCase2)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(old, nil).AnyTimes()
	tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).Return(old, nil)

	resp, _ := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase2, testSuiteEntryOrderCase1))
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "state must be saved once the reorder was accepted")
	raw, diags := resp.Private.GetKey(context.Background(), testSuiteEntryOrderPriorKey)
	require.False(t, diags.HasError())
	assert.JSONEq(t, `[{"ID":8,"Type":"testCase"},{"ID":9,"Type":"testCase"}]`, string(raw), "the order the suite had before")
}

// A reorder the service refused changed nothing: nothing is tracked.
func TestUnitTestSuiteEntryOrder_CreateTracksNothingWhenTheReorderIsRefused(t *testing.T) {
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1), nil)
	tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).Return(nil, errors.New("conflict"))
	resp, _ := testSuiteEntryOrderCreate(t, tp, testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderCase1))
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

// testSuiteEntryOrderAdopted creates the resource over a suite that listed case 8, case 9, suite 3
// and wanted suite 3, case 9, case 8, and returns what Delete needs.
func testSuiteEntryOrderAdopted(t *testing.T) (*TestSuiteEntryOrderResource, *resource.CreateResponse, *azdosdkmocks.MockTestplanClient, testSuiteEntryOrderModel) {
	t.Helper()
	testSuiteEntryOrderFastPoll(t)
	ctrl := gomock.NewController(t)
	tp := azdosdkmocks.NewMockTestplanClient(ctrl)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).
		Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderCase2, testSuiteEntryOrderSub), nil)
	tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).
		Return(testSuiteEntryOrderAPI(testSuiteEntryOrderSub, testSuiteEntryOrderCase2, testSuiteEntryOrderCase1), nil)
	m := testSuiteEntryOrderModelOf("Fabrikam", "10", testSuiteEntryOrderSub, testSuiteEntryOrderCase2, testSuiteEntryOrderCase1)
	resp, got := testSuiteEntryOrderCreate(t, tp, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	r := &TestSuiteEntryOrderResource{client: &client.AggregatedClient{TestPlanClient: tp, Ctx: context.Background()}}
	return r, resp, tp, got
}

func testSuiteEntryOrderDelete(t *testing.T, r *TestSuiteEntryOrderResource, created *resource.CreateResponse, state testSuiteEntryOrderModel) *resource.DeleteResponse {
	t.Helper()
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: testSuiteEntryOrderState(t, r, &state), Private: created.Private}, resp)
	return resp
}

// Delete sends the order the suite had and reads it back.
func TestUnitTestSuiteEntryOrder_DeletePutsTheRecordedOrderBackAndReadsItBack(t *testing.T) {
	r, created, tp, state := testSuiteEntryOrderAdopted(t)

	var sent []testplan.SuiteEntryUpdateParams
	gomock.InOrder(
		tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).
			Return(testSuiteEntryOrderAPI(testSuiteEntryOrderSub, testSuiteEntryOrderCase2, testSuiteEntryOrderCase1), nil).Times(2),
		tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args testplan.ReorderSuiteEntriesArgs) (*[]testplan.SuiteEntry, error) {
			sent = *args.SuiteEntries
			return testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderCase2, testSuiteEntryOrderSub), nil
		}),
		// the restore's own read-back
		tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).
			Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderCase2, testSuiteEntryOrderSub), nil),
	)
	resp := testSuiteEntryOrderDelete(t, r, created, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, sent, 3)
	assert.Equal(t, []int{8, 9, 3}, []int{*sent[0].Id, *sent[1].Id, *sent[2].Id}, "the order the suite had before")
}

// An entry removed since (by another resource) is not part of the restore; entries added since
// keep their place at the end. The suite must not be refused for it.
func TestUnitTestSuiteEntryOrder_DeleteRestoresTheSurvivorsOfARemovedEntry(t *testing.T) {
	r, created, tp, state := testSuiteEntryOrderAdopted(t)
	added := testSuiteEntryOrderEntry{ID: 40, Type: "testCase"}

	var sent []testplan.SuiteEntryUpdateParams
	now := testSuiteEntryOrderAPI(testSuiteEntryOrderSub, testSuiteEntryOrderCase1, added) // case 9 is gone, case 40 is new
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(now, nil).Times(2)
	tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args testplan.ReorderSuiteEntriesArgs) (*[]testplan.SuiteEntry, error) {
		sent = *args.SuiteEntries
		return testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderSub, added), nil
	})
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).Return(testSuiteEntryOrderAPI(testSuiteEntryOrderCase1, testSuiteEntryOrderSub, added), nil)

	resp := testSuiteEntryOrderDelete(t, r, created, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, sent, 3)
	assert.Equal(t, []int{8, 3, 40}, []int{*sent[0].Id, *sent[1].Id, *sent[2].Id})
}

// A restore the service refuses is an error that carries the API's message.
func TestUnitTestSuiteEntryOrder_DeleteReturnsTheAPIErrorOfARefusedRestore(t *testing.T) {
	r, created, tp, state := testSuiteEntryOrderAdopted(t)
	tp.EXPECT().GetSuiteEntries(gomock.Any(), gomock.Any()).
		Return(testSuiteEntryOrderAPI(testSuiteEntryOrderSub, testSuiteEntryOrderCase2, testSuiteEntryOrderCase1), nil).Times(2)
	tp.EXPECT().ReorderSuiteEntries(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF401: suite is locked"))

	resp := testSuiteEntryOrderDelete(t, r, created, state)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF401: suite is locked")
}
