//go:build all || resource_branchpolicy_min_reviewers

package branch

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase/policytest"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	minReviewersTestProject = "6ddb680c-093d-4953-9561-2266eb7af800"
	minReviewersTestRepo    = "11111111-2222-3333-4444-555555555555"
)

// ── typed fixtures: the state of the resource as the tests write it ──────────

type minReviewersModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Enabled   types.Bool   `tfsdk:"enabled"`
	Blocking  types.Bool   `tfsdk:"blocking"`
	Settings  types.List   `tfsdk:"settings"`

	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

type minReviewersSettingsModel struct {
	ReviewerCount                     types.Int64 `tfsdk:"reviewer_count"`
	SubmitterCanVote                  types.Bool  `tfsdk:"submitter_can_vote"`
	AllowCompletionWithRejectsOrWaits types.Bool  `tfsdk:"allow_completion_with_rejects_or_waits"`
	OnLastIterationRequireVote        types.Bool  `tfsdk:"on_last_iteration_require_vote"`
	OnEachIterationRequireVote        types.Bool  `tfsdk:"on_each_iteration_require_vote"`
	OnPushResetApprovedVotes          types.Bool  `tfsdk:"on_push_reset_approved_votes"`
	OnPushResetAllVotes               types.Bool  `tfsdk:"on_push_reset_all_votes"`
	LastPusherCannotApprove           types.Bool  `tfsdk:"last_pusher_cannot_approve"`
	Scope                             types.List  `tfsdk:"scope"`
}

func minReviewersSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"reviewer_count":                         types.Int64Type,
		"submitter_can_vote":                     types.BoolType,
		"allow_completion_with_rejects_or_waits": types.BoolType,
		"on_last_iteration_require_vote":         types.BoolType,
		"on_each_iteration_require_vote":         types.BoolType,
		"on_push_reset_approved_votes":           types.BoolType,
		"on_push_reset_all_votes":                types.BoolType,
		"last_pusher_cannot_approve":             types.BoolType,
		"scope":                                  types.ListType{ElemType: types.ObjectType{AttrTypes: scopeAttrTypes()}},
	}
}

func expandMinReviewers(ctx context.Context, m *minReviewersModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, minReviewersSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenMinReviewers(ctx context.Context, m *minReviewersModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, minReviewersSpec, m, pc, *projectID)
}

func minReviewersMatchTypeValidators() []validator.String {
	return policytest.MatchTypeAttribute(minReviewersSpec).Validators
}

func minReviewersMatchTypeDefault() defaults.String {
	return policytest.MatchTypeAttribute(minReviewersSpec).Default
}

// ── harness ──────────────────────────────────────────────────────────────────

type minReviewersHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema resource.SchemaResponse
}

func newMinReviewersHarness(t *testing.T) minReviewersHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	r := policytest.NewResource(minReviewersSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	h := minReviewersHarness{r: r, mock: mock}
	r.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h minReviewersHarness) plan(t *testing.T, m minReviewersModel) tfsdk.Plan {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: st.Raw}
}

func (h minReviewersHarness) state(t *testing.T, m minReviewersModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func minReviewersTestSettings(t *testing.T, mutate func(*minReviewersSettingsModel)) types.List {
	t.Helper()
	scope, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: scopeAttrTypes()}, []scopeModel{{
		RepositoryID:  types.StringValue(minReviewersTestRepo),
		RepositoryRef: types.StringValue("refs/heads/release"),
		MatchType:     types.StringValue("Exact"),
	}})
	require.False(t, diags.HasError())
	s := minReviewersSettingsModel{
		ReviewerCount:                     types.Int64Value(2),
		SubmitterCanVote:                  types.BoolValue(false),
		AllowCompletionWithRejectsOrWaits: types.BoolValue(false),
		OnLastIterationRequireVote:        types.BoolValue(false),
		OnEachIterationRequireVote:        types.BoolValue(false),
		OnPushResetApprovedVotes:          types.BoolValue(false),
		OnPushResetAllVotes:               types.BoolValue(false),
		LastPusherCannotApprove:           types.BoolValue(false),
		Scope:                             scope,
	}
	if mutate != nil {
		mutate(&s)
	}
	list, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: minReviewersSettingsAttrTypes()}, []minReviewersSettingsModel{s})
	require.False(t, diags.HasError())
	return list
}

// minReviewersPlanModel is what Terraform hands Create: configured fields known,
// the server-computed ones unknown.
func minReviewersPlanModel(t *testing.T) minReviewersModel {
	t.Helper()
	return minReviewersModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(minReviewersTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
		IsEnterpriseManaged: types.BoolUnknown(),
		Settings:            minReviewersTestSettings(t, nil),
	}
}

func minReviewersAPIConfig(id, revision int, settings map[string]interface{}) *policy.PolicyConfiguration {
	typeID := MinReviewerCount
	created := time.Date(2026, 12, 4, 9, 26, 2, 374314900, time.UTC)
	return &policy.PolicyConfiguration{
		Id:                  converter.Int(id),
		Revision:            converter.Int(revision),
		Type:                &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:           converter.Bool(true),
		IsBlocking:          converter.Bool(true),
		IsDeleted:           converter.Bool(false),
		IsEnterpriseManaged: converter.Bool(false),
		CreatedBy:           &webapi.IdentityRef{DisplayName: converter.String("Test Creator")},
		CreatedDate:         &azuredevops.Time{Time: created},
		Settings:            settings,
	}
}

func minReviewersAPISettings(count float64, extra map[string]interface{}) map[string]interface{} {
	s := map[string]interface{}{
		"minimumApproverCount":        count,
		"creatorVoteCounts":           false,
		"allowDownvotes":              false,
		"requireVoteOnLastIteration":  false,
		"resetOnSourcePush":           false,
		"blockLastPusherVote":         false,
		"requireVoteOnEachIteration":  false,
		"resetRejectionsOnSourcePush": false,
		"scope": []interface{}{map[string]interface{}{
			"repositoryId": minReviewersTestRepo, "refName": "refs/heads/release", "matchKind": "Exact",
		}},
	}
	for k, v := range extra {
		s[k] = v
	}
	return s
}

func (h minReviewersHarness) create(t *testing.T, m minReviewersModel) (*resource.CreateResponse, minReviewersModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out minReviewersModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// ── policy-022: the settings block ──────────────────────────────────────────

func TestUnitMinReviewers_SettingsBlockRequiresExactlyOne(t *testing.T) {
	h := newMinReviewersHarness(t)
	block := h.schema.Schema.Blocks["settings"]
	require.NotNil(t, block)

	run := func(list types.List) bool {
		failed := false
		for _, v := range block.(schema.ListNestedBlock).ListValidators() {
			resp := &validator.ListResponse{}
			v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: list}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	elem := types.ObjectType{AttrTypes: minReviewersSettingsAttrTypes()}
	assert.True(t, run(types.ListNull(elem)), "an omitted settings block is rejected at validation, not a panic in Create")
	assert.True(t, run(types.ListValueMust(elem, nil)), "an empty settings list is rejected")
	assert.False(t, run(minReviewersTestSettings(t, nil)), "one settings block is accepted")

	one := minReviewersTestSettings(t, nil)
	two := types.ListValueMust(one.ElementType(context.Background()), append(one.Elements(), one.Elements()...))
	assert.True(t, run(two), "two settings blocks are rejected")
}

func TestUnitMinReviewers_ExpandWithoutSettingsReturnsDiagnostic(t *testing.T) {
	model := minReviewersPlanModel(t)
	model.Settings = types.ListValueMust(types.ObjectType{AttrTypes: minReviewersSettingsAttrTypes()}, nil)

	assert.NotPanics(t, func() {
		cfg, _, diags := expandMinReviewers(context.Background(), &model)
		assert.True(t, diags.HasError(), "expand reports the missing settings block")
		assert.Nil(t, cfg)
	})
}

func TestUnitMinReviewers_CreateWithoutSettingsDoesNotCallTheAPI(t *testing.T) {
	h := newMinReviewersHarness(t) // a strict mock: any API call fails the test
	m := minReviewersPlanModel(t)
	m.Settings = types.ListValueMust(types.ObjectType{AttrTypes: minReviewersSettingsAttrTypes()}, nil)

	assert.NotPanics(t, func() {
		resp, _ := h.create(t, m)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

// ── policy-023: scope.match_type ─────────────────────────────────────────────

func TestUnitMinReviewers_MatchTypeValidator(t *testing.T) {
	validators := minReviewersMatchTypeValidators()
	run := func(v string) bool {
		failed := false
		for _, val := range validators {
			resp := &validator.StringResponse{}
			val.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	for _, ok := range []string{"Exact", "Prefix", "DefaultBranch"} {
		assert.False(t, run(ok), "%s is accepted", ok)
	}
	for _, bad := range []string{"exact", "Fuzzy", "Regex", ""} {
		assert.True(t, run(bad), "%q is rejected", bad)
	}
}

func TestUnitMinReviewers_MatchTypeDefaultsToExact(t *testing.T) {
	resp := &defaults.StringResponse{}
	minReviewersMatchTypeDefault().DefaultString(context.Background(), defaults.StringRequest{}, resp)
	assert.Equal(t, "Exact", resp.PlanValue.ValueString())
}

// ── policy-017..020: new attributes, state from the write's own response ─────

func TestUnitMinReviewers_Create_StateComesFromTheWriteResponse(t *testing.T) {
	h := newMinReviewersHarness(t)
	written := minReviewersAPIConfig(406, 1, minReviewersAPISettings(2, nil))

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)
	// No GetPolicyConfiguration expectation: a read straight after the write can
	// serve the old object, so Create must not issue one.

	resp, got := h.create(t, minReviewersPlanModel(t))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, sent.IsEnterpriseManaged, "an unset is_enterprise_managed is not sent")
	assert.Equal(t, "406", got.ID.ValueString())
	assert.Equal(t, int64(1), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	assert.False(t, got.IsEnterpriseManaged.ValueBool())
	assert.False(t, got.IsEnterpriseManaged.IsUnknown())
}

func TestUnitMinReviewers_Create_SendsIsEnterpriseManaged(t *testing.T) {
	h := newMinReviewersHarness(t)
	written := minReviewersAPIConfig(407, 1, minReviewersAPISettings(2, nil))
	written.IsEnterpriseManaged = converter.Bool(true)

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)

	m := minReviewersPlanModel(t)
	m.IsEnterpriseManaged = types.BoolValue(true)
	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

func TestUnitMinReviewers_Update_StateComesFromTheWriteResponse(t *testing.T) {
	h := newMinReviewersHarness(t)
	written := minReviewersAPIConfig(406, 2, minReviewersAPISettings(3, nil))

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			assert.Equal(t, 406, *a.ConfigurationId)
			return written, nil
		},
	)
	// A GET here would return revision 1 / two reviewers (the service is eventually
	// consistent after a write); the mock has no Get expectation, so Update must not read.

	prior := minReviewersPlanModel(t)
	prior.ID = types.StringValue("406")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Test Creator")
	prior.CreatedDate = types.StringValue("2026-12-04T09:26:02.3743149Z")
	prior.IsEnterpriseManaged = types.BoolValue(false)

	plan := prior
	plan.ID = types.StringUnknown()
	plan.Revision = types.Int64Unknown()
	plan.Settings = minReviewersTestSettings(t, func(s *minReviewersSettingsModel) { s.ReviewerCount = types.Int64Value(3) })

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got minReviewersModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(2), got.Revision.ValueInt64(), "the new revision comes from the PUT response")
	assert.Equal(t, int64(3), sent.Settings.(map[string]interface{})["minimumApproverCount"])
	var settings []minReviewersSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	assert.Equal(t, int64(3), settings[0].ReviewerCount.ValueInt64())
}

func TestUnitMinReviewers_Update_RejectsAnUnparsableID(t *testing.T) {
	h := newMinReviewersHarness(t)
	prior := minReviewersPlanModel(t)
	prior.ID = types.StringValue("not-a-number")
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, prior), State: h.state(t, prior)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitMinReviewers_Create_SurfacesAPIError(t *testing.T) {
	h := newMinReviewersHarness(t)
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := h.create(t, minReviewersPlanModel(t))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitMinReviewers_Read_RemovesAResourceDeletedOutsideTerraform(t *testing.T) {
	h := newMinReviewersHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)

	prior := minReviewersPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "state is removed on 404")
}

func TestUnitMinReviewers_Read_OtherErrorsAreReturned(t *testing.T) {
	h := newMinReviewersHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))

	prior := minReviewersPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a transient error does not drop the resource from state")
}

// ── on_push_reset_* round trip ───────────────────────────────────────────────

func TestUnitMinReviewers_ResetAllVotesReadsBackAsExclusiveWithResetApproved(t *testing.T) {
	// on_push_reset_all_votes and on_push_reset_approved_votes conflict in the
	// schema. The service stores resetOnSourcePush=true alongside
	// resetRejectionsOnSourcePush=true for "reset all votes"; reading both back as
	// true made a config that sets only on_push_reset_all_votes plan
	// on_push_reset_approved_votes=false and apply true.
	cases := map[string]struct {
		extra               map[string]interface{}
		wantAll, wantApprov bool
	}{
		"neither":       {nil, false, false},
		"approved only": {map[string]interface{}{"resetOnSourcePush": true}, false, true},
		"all (service sets both)": {
			map[string]interface{}{"resetOnSourcePush": true, "resetRejectionsOnSourcePush": true}, true, false,
		},
		"all (rejections only)": {map[string]interface{}{"resetRejectionsOnSourcePush": true}, true, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var model minReviewersModel
			diags := flattenMinReviewers(context.Background(), &model,
				minReviewersAPIConfig(1, 1, minReviewersAPISettings(2, tc.extra)), converter.String(minReviewersTestProject))
			require.False(t, diags.HasError(), "%v", diags)
			var settings []minReviewersSettingsModel
			require.False(t, model.Settings.ElementsAs(context.Background(), &settings, false).HasError())
			assert.Equal(t, tc.wantAll, settings[0].OnPushResetAllVotes.ValueBool())
			assert.Equal(t, tc.wantApprov, settings[0].OnPushResetApprovedVotes.ValueBool())
		})
	}
}

func TestUnitMinReviewers_ExpandResetAllVotesSendsBothFlags(t *testing.T) {
	m := minReviewersPlanModel(t)
	m.Settings = minReviewersTestSettings(t, func(s *minReviewersSettingsModel) { s.OnPushResetAllVotes = types.BoolValue(true) })
	cfg, _, diags := expandMinReviewers(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	settings := cfg.Settings.(map[string]interface{})
	assert.Equal(t, true, settings["resetRejectionsOnSourcePush"])
	assert.Equal(t, true, settings["resetOnSourcePush"])
}

// ── policy-100/101: the two unverified keys are not sent ────────────────────

func TestUnitMinReviewers_ExpandSendsOnlyKeysTheServiceKnows(t *testing.T) {
	// Live probe (2026-12-04): the service drops enforceTeamMemberCount and
	// allowCompletionWithRejectsOrWaitsFromNonRequiredReviewers (and any other
	// unknown key) from the stored settings, while every key below round-trips.
	m := minReviewersPlanModel(t)
	cfg, _, diags := expandMinReviewers(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	settings := cfg.Settings.(map[string]interface{})
	assert.NotContains(t, settings, "enforceTeamMemberCount")
	assert.NotContains(t, settings, "allowCompletionWithRejectsOrWaitsFromNonRequiredReviewers")
	assert.Len(t, settings, 9)
}

// ── policy-021: the data source ──────────────────────────────────────────────

type minReviewersDataHarness struct {
	d      datasource.DataSource
	mock   *azdosdkmocks.MockPolicyClient
	schema datasource.SchemaResponse
}

func newMinReviewersDataHarness(t *testing.T) minReviewersDataHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	d := policytest.NewDataSource(minReviewersSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	h := minReviewersDataHarness{d: d, mock: mock}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h minReviewersDataHarness) read(t *testing.T, id, projectID string) (*datasource.ReadResponse, minReviewersModel) {
	t.Helper()
	cfg := tfsdk.Config{Schema: h.schema.Schema}
	st := tfsdk.State{Schema: h.schema.Schema}
	m := minReviewersModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(projectID),
		Enabled: types.BoolNull(), Blocking: types.BoolNull(), Revision: types.Int64Null(),
		CreatedBy: types.StringNull(), CreatedDate: types.StringNull(), IsEnterpriseManaged: types.BoolNull(),
		Settings: types.ListNull(types.ObjectType{AttrTypes: minReviewersSettingsAttrTypes()}),
	}
	require.False(t, st.Set(context.Background(), m).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: st.Raw}}
	h.d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var out minReviewersModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestUnitMinReviewersDataSource_ReadsTheConfigurationWithTheResourcesAttributes(t *testing.T) {
	h := newMinReviewersDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.GetPolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			assert.Equal(t, 406, *a.ConfigurationId)
			assert.Equal(t, minReviewersTestProject, *a.Project)
			return minReviewersAPIConfig(406, 3, minReviewersAPISettings(4, map[string]interface{}{"creatorVoteCounts": true})), nil
		},
	)

	resp, got := h.read(t, "406", minReviewersTestProject)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "406", got.ID.ValueString())
	assert.True(t, got.Enabled.ValueBool())
	assert.True(t, got.Blocking.ValueBool())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	var settings []minReviewersSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	require.Len(t, settings, 1)
	assert.Equal(t, int64(4), settings[0].ReviewerCount.ValueInt64())
	assert.True(t, settings[0].SubmitterCanVote.ValueBool())
	var scopes []scopeModel
	require.False(t, settings[0].Scope.ElementsAs(context.Background(), &scopes, false).HasError())
	require.Len(t, scopes, 1)
	assert.Equal(t, "Exact", scopes[0].MatchType.ValueString())
}

func TestUnitMinReviewersDataSource_RejectsAConfigurationOfAnotherType(t *testing.T) {
	h := newMinReviewersDataHarness(t)
	cfg := minReviewersAPIConfig(406, 1, minReviewersAPISettings(2, nil))
	other := uuid.MustParse("0609b952-1397-4640-95ec-e00a01b2c241") // Build
	cfg.Type = &policy.PolicyTypeRef{Id: &other}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)

	resp, _ := h.read(t, "406", minReviewersTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a minimum number of reviewers")
}

func TestUnitMinReviewersDataSource_NotFoundIsAnError(t *testing.T) {
	h := newMinReviewersDataHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)
	resp, _ := h.read(t, "406", minReviewersTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestUnitMinReviewersDataSource_SoftDeletedIsNotFound(t *testing.T) {
	h := newMinReviewersDataHarness(t)
	cfg := minReviewersAPIConfig(406, 1, minReviewersAPISettings(2, nil))
	cfg.IsDeleted = converter.Bool(true)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)
	resp, _ := h.read(t, "406", minReviewersTestProject)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitMinReviewersDataSource_OtherErrorsAreReturnedAndBadIDsRejected(t *testing.T) {
	h := newMinReviewersDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
	resp, _ := h.read(t, "406", minReviewersTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")

	resp, _ = h.read(t, "abc", minReviewersTestProject) // no API call expected
	require.True(t, resp.Diagnostics.HasError())
}
