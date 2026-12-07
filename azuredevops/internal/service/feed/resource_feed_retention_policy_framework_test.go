//go:build all || feed

package feed

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	feedRetentionTestFeedID    = "11111111-1111-1111-1111-111111111111"
	feedRetentionTestProjectID = "22222222-2222-2222-2222-222222222222"
)

type feedRetentionHarness struct {
	r    *feedRetentionPolicyFrameworkResource
	mock *azdosdkmocks.MockFeedClient
}

func newFeedRetentionHarness(t *testing.T) feedRetentionHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	r := NewFeedRetentionPolicyResource().(*feedRetentionPolicyFrameworkResource)
	r.client = &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}
	r.settleInterval = time.Millisecond
	r.settleTimeout = 2 * time.Second
	return feedRetentionHarness{r: r, mock: mock}
}

func feedRetentionSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewFeedRetentionPolicyResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func feedRetentionModel(feedID, projectID string, count, days int64) feedRetentionPolicyModel {
	m := feedRetentionPolicyModel{
		ID:                                   types.StringValue(feedID),
		FeedID:                               types.StringValue(feedID),
		ProjectID:                            types.StringNull(),
		CountLimit:                           types.Int64Value(count),
		DaysToKeepRecentlyDownloadedPackages: types.Int64Value(days),
	}
	if projectID != "" {
		m.ProjectID = types.StringValue(projectID)
	}
	return m
}

func (h feedRetentionHarness) plan(t *testing.T, m feedRetentionPolicyModel) tfsdk.Plan {
	t.Helper()
	s := feedRetentionSchema(t).Schema
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func (h feedRetentionHarness) state(t *testing.T, m feedRetentionPolicyModel) tfsdk.State {
	t.Helper()
	s := feedRetentionSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func (h feedRetentionHarness) read(t *testing.T, m feedRetentionPolicyModel) *resource.ReadResponse {
	t.Helper()
	resp := &resource.ReadResponse{State: h.state(t, m)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, m)}, resp)
	return resp
}

func feedRetentionPolicy(count, days int) *feedapi.FeedRetentionPolicy {
	return &feedapi.FeedRetentionPolicy{CountLimit: converter.Int(count), DaysToKeepRecentlyDownloadedPackages: converter.Int(days)}
}

func feedRetentionHTTPError(status int) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(status), Message: converter.String("boom")}
}

func TestUnitFeedRetentionPolicy_Schema_RangesMatchTheService(t *testing.T) {
	// Verified live against the service: both fields are rejected when missing,
	// CountLimit outside 1-5000 and DaysToKeepRecentlyDownloadedPackages outside
	// 1-4000 are rejected, the bounds themselves are accepted.
	s := feedRetentionSchema(t).Schema
	assert.True(t, s.Attributes["count_limit"].IsRequired())
	assert.True(t, s.Attributes["days_to_keep_recently_downloaded_packages"].IsRequired())

	rejects := func(v validator.Int64, value int64) bool {
		resp := &validator.Int64Response{}
		v.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(value)}, resp)
		return resp.Diagnostics.HasError()
	}
	count, days := int64Between(1, 5000), int64Between(1, 4000)
	assert.False(t, rejects(count, 1))
	assert.False(t, rejects(count, 5000))
	assert.True(t, rejects(count, 0))
	assert.True(t, rejects(count, 5001))
	assert.False(t, rejects(days, 1))
	assert.False(t, rejects(days, 4000))
	assert.True(t, rejects(days, 0))
	assert.True(t, rejects(days, 4001))
}

func TestUnitFeedRetentionPolicy_Read_OnlyAMissingFeedOrPolicyRemovesState(t *testing.T) {
	cases := map[string]struct {
		policy  *feedapi.FeedRetentionPolicy
		err     error
		removed bool
		errored bool
	}{
		"values present":    {policy: feedRetentionPolicy(7, 9)},
		"feed 404":          {err: feedRetentionHTTPError(http.StatusNotFound), removed: true},
		"empty policy":      {policy: &feedapi.FeedRetentionPolicy{}, removed: true},
		"nil policy":        {removed: true},
		"server error 500":  {err: feedRetentionHTTPError(http.StatusInternalServerError), errored: true},
		"unauthorized 401":  {err: feedRetentionHTTPError(http.StatusUnauthorized), errored: true},
		"forbidden 403":     {err: feedRetentionHTTPError(http.StatusForbidden), errored: true},
		"transport failure": {err: errors.New("connection reset"), errored: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newFeedRetentionHarness(t)
			h.mock.EXPECT().GetFeedRetentionPolicies(gomock.Any(), feedapi.GetFeedRetentionPoliciesArgs{
				FeedId: converter.String(feedRetentionTestFeedID),
			}).Return(tc.policy, tc.err)

			resp := h.read(t, feedRetentionModel(feedRetentionTestFeedID, "", 1, 1))
			assert.Equal(t, tc.errored, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.errored {
				assert.False(t, resp.State.Raw.IsNull(), "a transient or auth failure must not drop the resource from state")
				return
			}
			assert.Equal(t, tc.removed, resp.State.Raw.IsNull())
			if !tc.removed {
				var got feedRetentionPolicyModel
				require.False(t, resp.State.Get(context.Background(), &got).HasError())
				assert.EqualValues(t, 7, got.CountLimit.ValueInt64())
				assert.EqualValues(t, 9, got.DaysToKeepRecentlyDownloadedPackages.ValueInt64())
			}
		})
	}
}

func TestUnitFeedRetentionPolicy_Read_ProjectScopedFeedPassesTheProject(t *testing.T) {
	h := newFeedRetentionHarness(t)
	h.mock.EXPECT().GetFeedRetentionPolicies(gomock.Any(), feedapi.GetFeedRetentionPoliciesArgs{
		FeedId:  converter.String(feedRetentionTestFeedID),
		Project: converter.String(feedRetentionTestProjectID),
	}).Return(feedRetentionPolicy(3, 4), nil)

	resp := h.read(t, feedRetentionModel(feedRetentionTestFeedID, feedRetentionTestProjectID, 1, 1))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedRetentionPolicyModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 3, got.CountLimit.ValueInt64())
	assert.Equal(t, feedRetentionTestProjectID, got.ProjectID.ValueString())
}

func TestUnitFeedRetentionPolicy_Create_StateComesFromTheWriteResponse(t *testing.T) {
	h := newFeedRetentionHarness(t)
	h.mock.EXPECT().SetFeedRetentionPolicies(gomock.Any(), feedapi.SetFeedRetentionPoliciesArgs{
		FeedId: converter.String(feedRetentionTestFeedID),
		Policy: feedRetentionPolicy(12, 34),
	}).Return(feedRetentionPolicy(12, 34), nil)
	// No GetFeedRetentionPolicies expectation: a read straight after the write must not be trusted or needed.

	plan := feedRetentionModel(feedRetentionTestFeedID, "", 12, 34)
	plan.ID = types.StringUnknown()
	resp := &resource.CreateResponse{State: h.state(t, plan)}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedRetentionPolicyModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, feedRetentionTestFeedID, got.ID.ValueString())
	assert.EqualValues(t, 12, got.CountLimit.ValueInt64())
	assert.EqualValues(t, 34, got.DaysToKeepRecentlyDownloadedPackages.ValueInt64())
}

func TestUnitFeedRetentionPolicy_Create_WaitsForAStaleReadToCatchUp(t *testing.T) {
	h := newFeedRetentionHarness(t)
	h.mock.EXPECT().SetFeedRetentionPolicies(gomock.Any(), gomock.Any()).Return(&feedapi.FeedRetentionPolicy{}, nil)
	reads := 0
	h.mock.EXPECT().GetFeedRetentionPolicies(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, feedapi.GetFeedRetentionPoliciesArgs) (*feedapi.FeedRetentionPolicy, error) {
			reads++
			switch {
			case reads <= 1:
				return &feedapi.FeedRetentionPolicy{}, nil // not visible yet
			case reads <= 3:
				return feedRetentionPolicy(1, 1), nil // the previous policy
			}
			return feedRetentionPolicy(12, 34), nil
		},
	).AnyTimes()

	plan := feedRetentionModel(feedRetentionTestFeedID, "", 12, 34)
	resp := &resource.CreateResponse{State: h.state(t, plan)}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedRetentionPolicyModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 12, got.CountLimit.ValueInt64())
	assert.EqualValues(t, 34, got.DaysToKeepRecentlyDownloadedPackages.ValueInt64())
	assert.Equal(t, 4, reads, "the read was repeated until it reflected the write")
}

func TestUnitFeedRetentionPolicy_Update_WaitsForAStaleReadToCatchUp(t *testing.T) {
	h := newFeedRetentionHarness(t)
	h.mock.EXPECT().SetFeedRetentionPolicies(gomock.Any(), feedapi.SetFeedRetentionPoliciesArgs{
		FeedId: converter.String(feedRetentionTestFeedID),
		Policy: feedRetentionPolicy(50, 60),
	}).Return(nil, nil)
	reads := 0
	h.mock.EXPECT().GetFeedRetentionPolicies(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, feedapi.GetFeedRetentionPoliciesArgs) (*feedapi.FeedRetentionPolicy, error) {
			reads++
			if reads <= 2 {
				return feedRetentionPolicy(10, 20), nil // the old values
			}
			return feedRetentionPolicy(50, 60), nil
		},
	).AnyTimes()

	state := feedRetentionModel(feedRetentionTestFeedID, "", 10, 20)
	plan := feedRetentionModel(feedRetentionTestFeedID, "", 50, 60)
	resp := &resource.UpdateResponse{State: h.state(t, state)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got feedRetentionPolicyModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 50, got.CountLimit.ValueInt64())
	assert.EqualValues(t, 60, got.DaysToKeepRecentlyDownloadedPackages.ValueInt64())
	assert.Equal(t, 3, reads)
}

func TestUnitFeedRetentionPolicy_Update_StateComesFromTheWriteResponse(t *testing.T) {
	h := newFeedRetentionHarness(t)
	h.mock.EXPECT().SetFeedRetentionPolicies(gomock.Any(), gomock.Any()).Return(feedRetentionPolicy(50, 60), nil)

	state := feedRetentionModel(feedRetentionTestFeedID, feedRetentionTestProjectID, 10, 20)
	plan := feedRetentionModel(feedRetentionTestFeedID, feedRetentionTestProjectID, 50, 60)
	resp := &resource.UpdateResponse{State: h.state(t, state)}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedRetentionPolicyModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 50, got.CountLimit.ValueInt64())
}

func TestUnitFeedRetentionPolicy_Create_TimesOutWhenTheReadNeverCatchesUp(t *testing.T) {
	h := newFeedRetentionHarness(t)
	h.r.settleTimeout = 30 * time.Millisecond
	h.mock.EXPECT().SetFeedRetentionPolicies(gomock.Any(), gomock.Any()).Return(nil, nil)
	h.mock.EXPECT().GetFeedRetentionPolicies(gomock.Any(), gomock.Any()).Return(feedRetentionPolicy(1, 1), nil).AnyTimes()

	plan := feedRetentionModel(feedRetentionTestFeedID, "", 12, 34)
	resp := &resource.CreateResponse{State: h.state(t, plan)}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, plan)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestUnitFeedRetentionPolicy_Create_WriteErrorIsReturned(t *testing.T) {
	h := newFeedRetentionHarness(t)
	h.mock.EXPECT().SetFeedRetentionPolicies(gomock.Any(), gomock.Any()).Return(nil, feedRetentionHTTPError(http.StatusBadRequest))

	plan := feedRetentionModel(feedRetentionTestFeedID, "", 12, 34)
	resp := &resource.CreateResponse{State: h.state(t, plan)}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, plan)}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitFeedRetentionPolicy_Delete(t *testing.T) {
	cases := map[string]struct {
		err     error
		errored bool
	}{
		"deleted":              {},
		"already gone (404)":   {err: feedRetentionHTTPError(http.StatusNotFound)},
		"server error":         {err: feedRetentionHTTPError(http.StatusInternalServerError), errored: true},
		"transport failure":    {err: errors.New("connection reset"), errored: true},
		"forbidden is not 404": {err: feedRetentionHTTPError(http.StatusForbidden), errored: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newFeedRetentionHarness(t)
			h.mock.EXPECT().DeleteFeedRetentionPolicies(gomock.Any(), feedapi.DeleteFeedRetentionPoliciesArgs{
				FeedId: converter.String(feedRetentionTestFeedID),
			}).Return(tc.err)
			m := feedRetentionModel(feedRetentionTestFeedID, "", 1, 1)
			resp := &resource.DeleteResponse{State: h.state(t, m)}
			h.r.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, m)}, resp)
			assert.Equal(t, tc.errored, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestUnitFeedRetentionPolicy_ImportState(t *testing.T) {
	cases := map[string]struct {
		id        string
		wantFeed  string
		wantProj  string
		wantError bool
	}{
		"feed only":          {id: feedRetentionTestFeedID, wantFeed: feedRetentionTestFeedID},
		"project and feed":   {id: feedRetentionTestProjectID + "/" + feedRetentionTestFeedID, wantFeed: feedRetentionTestFeedID, wantProj: feedRetentionTestProjectID},
		"empty":              {id: "", wantError: true},
		"not a uuid":         {id: "my-feed", wantError: true},
		"empty project part": {id: "/" + feedRetentionTestFeedID, wantError: true},
		"empty feed part":    {id: feedRetentionTestProjectID + "/", wantError: true},
		"three parts":        {id: feedRetentionTestProjectID + "/" + feedRetentionTestFeedID + "/" + feedRetentionTestFeedID, wantError: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newFeedRetentionHarness(t)
			s := feedRetentionSchema(t).Schema
			resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
			h.r.ImportState(context.Background(), resource.ImportStateRequest{ID: tc.id}, resp)
			require.Equal(t, tc.wantError, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.wantError {
				return
			}
			var got feedRetentionPolicyModel
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			assert.Equal(t, tc.wantFeed, got.ID.ValueString())
			assert.Equal(t, tc.wantFeed, got.FeedID.ValueString())
			assert.Equal(t, tc.wantProj, got.ProjectID.ValueString())
		})
	}
}

// ── data source ───────────────────────────────────────────────────────────────

func feedRetentionDataSourceRun(t *testing.T, mock *azdosdkmocks.MockFeedClient, feedID, projectID string) (*datasource.ReadResponse, feedRetentionPolicyDataSourceModel) {
	t.Helper()
	d := NewFeedRetentionPolicyDataSource().(*feedRetentionPolicyDataSource)
	d.client = &client.AggregatedClient{FeedClient: mock, Ctx: context.Background()}
	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())

	cfgModel := feedRetentionPolicyDataSourceModel{
		FeedID:                               types.StringValue(feedID),
		ProjectID:                            types.StringNull(),
		ID:                                   types.StringNull(),
		CountLimit:                           types.Int64Null(),
		DaysToKeepRecentlyDownloadedPackages: types.Int64Null(),
	}
	if projectID != "" {
		cfgModel.ProjectID = types.StringValue(projectID)
	}
	raw := tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: sch.Schema, Raw: raw}
	require.False(t, st.Set(context.Background(), &cfgModel).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sch.Schema, Raw: st.Raw}}, resp)
	var got feedRetentionPolicyDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUnitFeedRetentionPolicyDataSource_Read_Values(t *testing.T) {
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	mock.EXPECT().GetFeedRetentionPolicies(gomock.Any(), feedapi.GetFeedRetentionPoliciesArgs{
		FeedId:  converter.String(feedRetentionTestFeedID),
		Project: converter.String(feedRetentionTestProjectID),
	}).Return(feedRetentionPolicy(15, 25), nil)

	resp, got := feedRetentionDataSourceRun(t, mock, feedRetentionTestFeedID, feedRetentionTestProjectID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, feedRetentionTestFeedID, got.ID.ValueString())
	assert.Equal(t, feedRetentionTestProjectID, got.ProjectID.ValueString())
	assert.EqualValues(t, 15, got.CountLimit.ValueInt64())
	assert.EqualValues(t, 25, got.DaysToKeepRecentlyDownloadedPackages.ValueInt64())
}

func TestUnitFeedRetentionPolicyDataSource_Read_NoPolicyIsNull(t *testing.T) {
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	mock.EXPECT().GetFeedRetentionPolicies(gomock.Any(), gomock.Any()).Return(&feedapi.FeedRetentionPolicy{}, nil)

	resp, got := feedRetentionDataSourceRun(t, mock, feedRetentionTestFeedID, "")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, feedRetentionTestFeedID, got.ID.ValueString())
	assert.True(t, got.CountLimit.IsNull())
	assert.True(t, got.DaysToKeepRecentlyDownloadedPackages.IsNull())
}

func TestUnitFeedRetentionPolicyDataSource_Read_Errors(t *testing.T) {
	for name, err := range map[string]error{
		"missing feed":   feedRetentionHTTPError(http.StatusNotFound),
		"server error":   feedRetentionHTTPError(http.StatusInternalServerError),
		"unauthorized":   feedRetentionHTTPError(http.StatusUnauthorized),
		"transport fail": errors.New("connection reset"),
	} {
		t.Run(name, func(t *testing.T) {
			mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
			mock.EXPECT().GetFeedRetentionPolicies(gomock.Any(), gomock.Any()).Return(nil, err)
			resp, _ := feedRetentionDataSourceRun(t, mock, feedRetentionTestFeedID, "")
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestUnitFeedRetentionPolicyDataSource_Schema(t *testing.T) {
	var sch datasource.SchemaResponse
	NewFeedRetentionPolicyDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	assert.True(t, sch.Schema.Attributes["feed_id"].IsRequired())
	assert.True(t, sch.Schema.Attributes["project_id"].IsOptional())
	for _, n := range []string{"id", "count_limit", "days_to_keep_recently_downloaded_packages"} {
		assert.True(t, sch.Schema.Attributes[n].IsComputed(), n)
		assert.False(t, sch.Schema.Attributes[n].IsOptional(), n)
	}
}
