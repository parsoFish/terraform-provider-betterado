//go:build all || test_09

package testplan

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	test09TesterA = "11111111-1111-1111-1111-111111111111"
	test09TesterB = "22222222-2222-2222-2222-222222222222"
)

func test09TesterResource(m *azdosdkmocks.MockTestplanClient) *TestPointTesterResource {
	return &TestPointTesterResource{client: &client.AggregatedClient{TestPlanClient: m, Ctx: context.Background()}}
}

func test09TesterPlan(testerID string) testPointTesterModel {
	return testPointTesterModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue("Fabrikam"), PlanID: types.StringValue("7"), SuiteID: types.StringValue("8"),
		PointID: types.StringValue("5"), TesterID: types.StringValue(testerID),
		TesterDisplayName: types.StringUnknown(), TesterUniqueName: types.StringUnknown(),
	}
}

func test09TesterPoint(testerID string) testplan.TestPoint {
	point := testplan.TestPoint{Id: converter.Int(5)}
	if testerID != "" {
		point.Tester = &webapi.IdentityRef{Id: converter.String(testerID), DisplayName: converter.String("Name " + testerID[:2]), UniqueName: converter.String("unique-" + testerID[:2])}
	}
	return point
}

func test09TesterList(points ...testplan.TestPoint) *testplan.GetPointsListResponseValue {
	return &testplan.GetPointsListResponseValue{Value: points}
}

func test09ShortSettle(t *testing.T) {
	t.Helper()
	oldTimeout, oldInterval := testPointTesterSettleTimeout, testPointTesterSettleInterval
	testPointTesterSettleTimeout, testPointTesterSettleInterval = 60*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { testPointTesterSettleTimeout, testPointTesterSettleInterval = oldTimeout, oldInterval })
}

func TestUnitTestPointTesterResource_Schema(t *testing.T) {
	r := NewTestPointTesterResource()
	meta := resource.MetadataResponse{}
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_test_point_tester", meta.TypeName)

	s := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &s)
	require.False(t, s.Diagnostics.HasError(), "%v", s.Diagnostics)
	attrs := s.Schema.Attributes
	for _, name := range []string{"project_id", "plan_id", "suite_id", "point_id", "tester_id"} {
		assert.True(t, attrs[name].IsRequired(), name)
	}
	for _, name := range []string{"id", "tester_display_name", "tester_unique_name"} {
		assert.True(t, attrs[name].IsComputed(), name)
	}
}

func TestUnitTestPointTesterResource_AdoptTrustsThePatchResponseAndRecordsThePriorTester(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	// One read before the write (the prior tester); none after it.
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.GetPointsListArgs) (*testplan.GetPointsListResponseValue, error) {
			assert.Equal(t, "5", *args.TestPointIds)
			assert.Equal(t, 7, *args.PlanId)
			assert.Equal(t, 8, *args.SuiteId)
			return test09TesterList(test09TesterPoint(test09TesterB)), nil
		},
	).Times(1)
	m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.UpdateTestPointsArgs) (*[]testplan.TestPoint, error) {
			require.Len(t, *args.TestPointUpdateParams, 1)
			update := (*args.TestPointUpdateParams)[0]
			assert.Equal(t, 5, *update.Id)
			assert.Equal(t, test09TesterA, *update.Tester.Id)
			assert.Equal(t, "Fabrikam", *args.Project)
			got := []testplan.TestPoint{test09TesterPoint(test09TesterA)}
			return &got, nil
		},
	)

	state, prior, err := test09TesterResource(m).testPointTesterAdopt(context.Background(), test09TesterPlan(test09TesterA))

	require.NoError(t, err)
	assert.Equal(t, testPointTesterPrior{ID: test09TesterB}, prior)
	assert.Equal(t, "Fabrikam/7/8/5", state.ID.ValueString())
	assert.Equal(t, test09TesterA, state.TesterID.ValueString())
	assert.Equal(t, "Name 11", state.TesterDisplayName.ValueString())
	assert.Equal(t, "unique-11", state.TesterUniqueName.ValueString())
}

func TestUnitTestPointTesterResource_AdoptPollsWhenTheWriteResponseIsStale(t *testing.T) {
	test09ShortSettle(t)
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	stale := []testplan.TestPoint{test09TesterPoint(test09TesterB)}
	gomock.InOrder(
		// prior read: unassigned
		m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint("")), nil),
		m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).Return(&stale, nil),
		// the read straight after the write still shows the old tester, then catches up
		m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint(test09TesterB)), nil),
		m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint(test09TesterA)), nil),
	)

	state, prior, err := test09TesterResource(m).testPointTesterAdopt(context.Background(), test09TesterPlan(test09TesterA))

	require.NoError(t, err)
	assert.Equal(t, testPointTesterPrior{}, prior)
	assert.Equal(t, test09TesterA, state.TesterID.ValueString())
}

func TestUnitTestPointTesterResource_AdoptTimesOutWithAClearError(t *testing.T) {
	test09ShortSettle(t)
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	stale := []testplan.TestPoint{test09TesterPoint(test09TesterB)}
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint(test09TesterB)), nil).AnyTimes()
	m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).Return(&stale, nil)

	_, _, err := test09TesterResource(m).testPointTesterAdopt(context.Background(), test09TesterPlan(test09TesterA))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not report tester "+test09TesterA)
}

// The record is saved before the write and the resource is kept as soon as the write is accepted,
// so a settle that fails afterwards cannot lose the tester the point had.
func TestUnitTestPointTesterResource_AdoptRecordsBeforeTheWriteAndKeepsTheResourceWhenTheSettleFails(t *testing.T) {
	test09ShortSettle(t)
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	stale := []testplan.TestPoint{test09TesterPoint(test09TesterB)}
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint(test09TesterB)), nil).AnyTimes()
	m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).Return(&stale, nil)

	var order []string
	var recorded testPointTesterPrior
	_, _, err := test09TesterResource(m).testPointTesterAdoptThen(context.Background(), test09TesterPlan(test09TesterA), testPointTesterAdoptHooks{
		record: func(p testPointTesterPrior) diag.Diagnostics {
			order = append(order, "record")
			recorded = p
			return nil
		},
		accepted: func(testPointTesterKey) { order = append(order, "accepted") },
	})

	require.Error(t, err, "the settle fails")
	assert.Equal(t, []string{"record", "accepted"}, order, "recorded before the write, kept once it was accepted")
	assert.Equal(t, testPointTesterPrior{ID: test09TesterB}, recorded)
}

func TestUnitTestPointTesterResource_AdoptStopsBeforeTheWriteWhenTheRecordCannotBeSaved(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint(test09TesterB)), nil)
	// no UpdateTestPoints expectation: a write fails the test

	_, _, err := test09TesterResource(m).testPointTesterAdoptThen(context.Background(), test09TesterPlan(test09TesterA), testPointTesterAdoptHooks{
		record: func(testPointTesterPrior) diag.Diagnostics {
			var d diag.Diagnostics
			d.AddError("private state", "the record cannot be saved")
			return d
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the record cannot be saved")
}

func TestUnitTestPointTesterResource_AdoptStopsPollingWhenTheContextIsCancelled(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	stale := []testplan.TestPoint{test09TesterPoint(test09TesterB)}
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint(test09TesterB)), nil).AnyTimes()
	m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).Return(&stale, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := test09TesterResource(m).testPointTesterAdopt(ctx, test09TesterPlan(test09TesterA))

	require.ErrorIs(t, err, context.Canceled)
}

func TestUnitTestPointTesterResource_AdoptFailsWhenThePointIsNotInTheSuite(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(), nil)

	_, _, err := test09TesterResource(m).testPointTesterAdopt(context.Background(), test09TesterPlan(test09TesterA))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "test point 5 is not in suite 8 of plan 7")
}

func TestUnitTestPointTesterResource_AdoptReturnsTheWriteError(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint("")), nil)
	m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	_, _, err := test09TesterResource(m).testPointTesterAdopt(context.Background(), test09TesterPlan(test09TesterA))

	require.ErrorContains(t, err, "denied")
}

func TestUnitTestPointTesterResource_AdoptKeepsTheConfiguredSpellingOfTheIdentity(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	upper := "AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA"
	lower := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	got := []testplan.TestPoint{test09TesterPoint(lower)}
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint("")), nil)
	m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).Return(&got, nil)

	state, _, err := test09TesterResource(m).testPointTesterAdopt(context.Background(), test09TesterPlan(upper))

	require.NoError(t, err)
	assert.Equal(t, upper, state.TesterID.ValueString())
}

func test09TesterState(t *testing.T, model testPointTesterModel) (resource.ReadRequest, *resource.ReadResponse) {
	t.Helper()
	ctx := context.Background()
	s := resource.SchemaResponse{}
	NewTestPointTesterResource().Schema(ctx, resource.SchemaRequest{}, &s)
	state := tfsdk.State{Schema: s.Schema, Raw: tftypes.NewValue(s.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &model).HasError())
	return resource.ReadRequest{State: state}, &resource.ReadResponse{State: state}
}

func test09TesterStored() testPointTesterModel {
	m := test09TesterPlan(test09TesterA)
	m.ID = types.StringValue("Fabrikam/7/8/5")
	m.TesterDisplayName = types.StringValue("Name 11")
	m.TesterUniqueName = types.StringValue("unique-11")
	return m
}

func TestUnitTestPointTesterResource_ReadReflectsADriftedTester(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint(test09TesterB)), nil)
	req, resp := test09TesterState(t, test09TesterStored())

	test09TesterResource(m).Read(context.Background(), req, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out testPointTesterModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.Equal(t, test09TesterB, out.TesterID.ValueString())
	assert.Equal(t, "Name 22", out.TesterDisplayName.ValueString())
}

func TestUnitTestPointTesterResource_ReadUnassignedPointClearsTheTester(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(test09TesterPoint("")), nil)
	req, resp := test09TesterState(t, test09TesterStored())

	test09TesterResource(m).Read(context.Background(), req, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out testPointTesterModel
	require.False(t, resp.State.Get(context.Background(), &out).HasError())
	assert.True(t, out.TesterID.IsNull())
}

func TestUnitTestPointTesterResource_ReadRemovesAPointThePointListNoLongerHas(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(test09TesterList(), nil)
	req, resp := test09TesterState(t, test09TesterStored())

	test09TesterResource(m).Read(context.Background(), req, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestUnitTestPointTesterResource_ReadRemovesOnA404AndReturnsOtherErrors(t *testing.T) {
	status := 404
	notFound := azuredevops.WrappedError{StatusCode: &status}
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	gomock.InOrder(
		m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(nil, notFound),
		m.EXPECT().GetPointsList(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")),
	)

	req, resp := test09TesterState(t, test09TesterStored())
	test09TesterResource(m).Read(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())

	req, resp = test09TesterState(t, test09TesterStored())
	test09TesterResource(m).Read(context.Background(), req, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestUnitTestPointTesterResource_ReleaseRestoresThePriorTester(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	restored := []testplan.TestPoint{test09TesterPoint(test09TesterB)}
	m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args testplan.UpdateTestPointsArgs) (*[]testplan.TestPoint, error) {
			assert.Equal(t, test09TesterB, *(*args.TestPointUpdateParams)[0].Tester.Id)
			return &restored, nil
		},
	)

	warning, err := test09TesterResource(m).testPointTesterRelease(context.Background(), test09TesterStored(), testPointTesterPrior{ID: test09TesterB})

	require.NoError(t, err)
	assert.Empty(t, warning)
}

func TestUnitTestPointTesterResource_ReleaseWithoutAPriorTesterWarnsAndWritesNothing(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))

	warning, err := test09TesterResource(m).testPointTesterRelease(context.Background(), test09TesterStored(), testPointTesterPrior{})

	require.NoError(t, err)
	assert.Contains(t, warning, "no documented way to unassign")
}

func TestUnitTestPointTesterResource_ReleaseWhenThePriorTesterIsTheAssignedOneWritesNothing(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))

	warning, err := test09TesterResource(m).testPointTesterRelease(context.Background(), test09TesterStored(), testPointTesterPrior{ID: test09TesterA})

	require.NoError(t, err)
	assert.Empty(t, warning)
}

func TestUnitTestPointTesterResource_ReleaseToleratesAPointThatIsGone(t *testing.T) {
	status := 404
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})

	_, err := test09TesterResource(m).testPointTesterRelease(context.Background(), test09TesterStored(), testPointTesterPrior{ID: test09TesterB})

	require.NoError(t, err)
}

func TestUnitTestPointTesterResource_ReleaseReturnsOtherErrors(t *testing.T) {
	m := azdosdkmocks.NewMockTestplanClient(gomock.NewController(t))
	m.EXPECT().UpdateTestPoints(gomock.Any(), gomock.Any()).Return(nil, errors.New("denied"))

	_, err := test09TesterResource(m).testPointTesterRelease(context.Background(), test09TesterStored(), testPointTesterPrior{ID: test09TesterB})

	require.ErrorContains(t, err, "denied")
}

func TestUnitTestPointTesterResource_ImportStateParsesFourParts(t *testing.T) {
	ctx := context.Background()
	s := resource.SchemaResponse{}
	NewTestPointTesterResource().Schema(ctx, resource.SchemaRequest{}, &s)
	newResp := func() *resource.ImportStateResponse {
		return &resource.ImportStateResponse{State: tfsdk.State{Schema: s.Schema, Raw: tftypes.NewValue(s.Schema.Type().TerraformType(ctx), nil)}}
	}

	resp := newResp()
	NewTestPointTesterResource().(*TestPointTesterResource).ImportState(ctx, resource.ImportStateRequest{ID: "Fabrikam/7/8/5"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out testPointTesterModel
	// The tester attributes are not imported; they are read after the import.
	require.False(t, resp.State.GetAttribute(ctx, path.Root("point_id"), &out.PointID).HasError())
	assert.Equal(t, "5", out.PointID.ValueString())

	for _, bad := range []string{"", "Fabrikam", "Fabrikam/7/8", "Fabrikam/7/8/x", "Fabrikam/7/0/5", "/7/8/5", "Fabrikam/7/8/5/9"} {
		resp := newResp()
		NewTestPointTesterResource().(*TestPointTesterResource).ImportState(ctx, resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

func TestUnitTestPointTesterResource_Validators(t *testing.T) {
	assert.True(t, testPointTesterNumericID.MatchString("12"))
	for _, bad := range []string{"", "0", "01", "-1", "1a"} {
		assert.False(t, testPointTesterNumericID.MatchString(bad), bad)
	}
}

// testPointTesterAdopt assigns the planned tester to an existing point. It returns the
// model as the point reads back and the tester the point had before, which destroy restores.
func (r *TestPointTesterResource) testPointTesterAdopt(ctx context.Context, plan testPointTesterModel) (testPointTesterModel, testPointTesterPrior, error) {
	return r.testPointTesterAdoptThen(ctx, plan, testPointTesterAdoptHooks{})
}
