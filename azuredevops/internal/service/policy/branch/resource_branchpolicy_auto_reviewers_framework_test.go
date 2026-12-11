//go:build all || resource_branchpolicy_auto_reviewers

package branch

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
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
	autoReviewersTestProject  = "6ddb680c-093d-4953-9561-2266eb7af800"
	autoReviewersTestRepo     = "11111111-2222-3333-4444-555555555555"
	autoReviewersTestReviewer = "99999999-aaaa-bbbb-cccc-000000000001"
)

// ── typed fixtures: the state of the resource as the tests write it ──────────

type autoReviewersModel struct {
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

type autoReviewersSettingsModel struct {
	AutoReviewerIDs          types.List   `tfsdk:"auto_reviewer_ids"`
	PathFilters              types.List   `tfsdk:"path_filters"`
	Message                  types.String `tfsdk:"message"`
	SubmitterCanVote         types.Bool   `tfsdk:"submitter_can_vote"`
	MinimumNumberOfReviewers types.Int64  `tfsdk:"minimum_number_of_reviewers"`
	Scope                    types.List   `tfsdk:"scope"`
}

func autoReviewersSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"auto_reviewer_ids":           types.ListType{ElemType: types.StringType},
		"path_filters":                types.ListType{ElemType: types.StringType},
		"message":                     types.StringType,
		"submitter_can_vote":          types.BoolType,
		"minimum_number_of_reviewers": types.Int64Type,
		"scope":                       types.ListType{ElemType: types.ObjectType{AttrTypes: scopeAttrTypes()}},
	}
}

// ── harness ──────────────────────────────────────────────────────────────────

type autoReviewersHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema resource.SchemaResponse
}

func newAutoReviewersHarness(t *testing.T) autoReviewersHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	r := policytest.NewResource(autoReviewersSpec, &client.AggregatedClient{PolicyClient: mock})
	h := autoReviewersHarness{r: r, mock: mock}
	r.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h autoReviewersHarness) plan(t *testing.T, m autoReviewersModel) tfsdk.Plan {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: st.Raw}
}

func (h autoReviewersHarness) state(t *testing.T, m autoReviewersModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func autoReviewersTestStrings(t *testing.T, values ...string) types.List {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), types.StringType, values)
	require.False(t, diags.HasError())
	return list
}

func autoReviewersTestSettings(t *testing.T, mutate func(*autoReviewersSettingsModel)) types.List {
	t.Helper()
	scope, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: scopeAttrTypes()}, []scopeModel{{
		RepositoryID:  types.StringValue(autoReviewersTestRepo),
		RepositoryRef: types.StringValue("refs/heads/release"),
		MatchType:     types.StringValue("Exact"),
	}})
	require.False(t, diags.HasError())
	s := autoReviewersSettingsModel{
		AutoReviewerIDs:          autoReviewersTestStrings(t, autoReviewersTestReviewer),
		PathFilters:              autoReviewersTestStrings(t, "*/API*.cs"),
		Message:                  types.StringValue("auto"),
		SubmitterCanVote:         types.BoolValue(false),
		MinimumNumberOfReviewers: types.Int64Value(1),
		Scope:                    scope,
	}
	if mutate != nil {
		mutate(&s)
	}
	list, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: autoReviewersSettingsAttrTypes()}, []autoReviewersSettingsModel{s})
	require.False(t, diags.HasError())
	return list
}

// autoReviewersPlanModel is what Terraform hands Create: configured fields known,
// the server-computed ones unknown.
func autoReviewersPlanModel(t *testing.T) autoReviewersModel {
	t.Helper()
	return autoReviewersModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(autoReviewersTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
		IsEnterpriseManaged: types.BoolUnknown(),
		Settings:            autoReviewersTestSettings(t, nil),
	}
}

func autoReviewersAPIConfig(id, revision int, settings map[string]interface{}) *policy.PolicyConfiguration {
	typeID := AutoReviewers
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

func autoReviewersAPISettings(minimum float64, extra map[string]interface{}) map[string]interface{} {
	s := map[string]interface{}{
		"creatorVoteCounts":    false,
		"message":              "auto",
		"minimumApproverCount": minimum,
		"requiredReviewerIds":  []interface{}{autoReviewersTestReviewer},
		"filenamePatterns":     []interface{}{"*/API*.cs"},
		"scope": []interface{}{map[string]interface{}{
			"repositoryId": autoReviewersTestRepo, "refName": "refs/heads/release", "matchKind": "Exact",
		}},
	}
	for k, v := range extra {
		s[k] = v
	}
	return s
}

func (h autoReviewersHarness) create(t *testing.T, m autoReviewersModel) (*resource.CreateResponse, autoReviewersModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out autoReviewersModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// ── policy-031..034: new attributes, state from the write's own response ─────

func TestUnitAutoReviewers_Update_StateComesFromTheWriteResponse(t *testing.T) {
	h := newAutoReviewersHarness(t)
	written := autoReviewersAPIConfig(406, 2, autoReviewersAPISettings(2, map[string]interface{}{"message": "renamed"}))

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			assert.Equal(t, 406, *a.ConfigurationId)
			return written, nil
		},
	)
	// A GET here would return revision 1 and the old message (the service is
	// eventually consistent after a write); the mock has no Get expectation, so
	// Update must not read.

	prior := autoReviewersPlanModel(t)
	prior.ID = types.StringValue("406")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Test Creator")
	prior.CreatedDate = types.StringValue("2026-12-04T09:26:02.3743149Z")
	prior.IsEnterpriseManaged = types.BoolValue(false)

	plan := prior
	plan.Revision = types.Int64Unknown()
	plan.Settings = autoReviewersTestSettings(t, func(s *autoReviewersSettingsModel) {
		s.MinimumNumberOfReviewers = types.Int64Value(2)
		s.Message = types.StringValue("renamed")
	})

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got autoReviewersModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(2), got.Revision.ValueInt64(), "the new revision comes from the PUT response")
	assert.Equal(t, int64(2), sent.Settings.(map[string]interface{})["minimumApproverCount"])
	var settings []autoReviewersSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	assert.Equal(t, int64(2), settings[0].MinimumNumberOfReviewers.ValueInt64())
	assert.Equal(t, "renamed", settings[0].Message.ValueString())
}

func TestUnitAutoReviewers_Create_RejectsAResponseWithoutAnID(t *testing.T) {
	h := newAutoReviewersHarness(t)
	written := autoReviewersAPIConfig(1, 1, autoReviewersAPISettings(1, nil))
	written.Id = nil
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(written, nil)
	assert.NotPanics(t, func() {
		resp, _ := h.create(t, autoReviewersPlanModel(t))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitAutoReviewers_Read_PopulatesTheEnvelopeAttributes(t *testing.T) {
	h := newAutoReviewersHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(
		autoReviewersAPIConfig(406, 5, autoReviewersAPISettings(3, nil)), nil,
	)

	prior := autoReviewersPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got autoReviewersModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(5), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	assert.False(t, got.IsEnterpriseManaged.IsNull())
}
