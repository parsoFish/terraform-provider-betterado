//go:build all || resource_branchpolicy_min_reviewers

package branch

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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
	r := policytest.NewResource(minReviewersSpec, &client.AggregatedClient{PolicyClient: mock})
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

// ── policy-017..020: new attributes, state from the write's own response ─────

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
