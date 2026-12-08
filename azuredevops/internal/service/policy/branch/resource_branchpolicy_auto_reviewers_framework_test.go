//go:build all || resource_branchpolicy_auto_reviewers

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

func expandAutoReviewers(ctx context.Context, m *autoReviewersModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, autoReviewersSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenAutoReviewers(ctx context.Context, m *autoReviewersModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, autoReviewersSpec, m, pc, *projectID)
}

func autoReviewersMatchTypeValidators() []validator.String {
	return policytest.MatchTypeAttribute(autoReviewersSpec).Validators
}

func autoReviewersMatchTypeDefault() defaults.String {
	return policytest.MatchTypeAttribute(autoReviewersSpec).Default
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
	r := policytest.NewResource(autoReviewersSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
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

// ── policy-036: the settings block ──────────────────────────────────────────

func TestUnitAutoReviewers_SettingsBlockRequiresExactlyOne(t *testing.T) {
	h := newAutoReviewersHarness(t)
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

	elem := types.ObjectType{AttrTypes: autoReviewersSettingsAttrTypes()}
	assert.True(t, run(types.ListNull(elem)), "an omitted settings block is rejected at validation, not a panic in Create")
	assert.True(t, run(types.ListValueMust(elem, nil)), "an empty settings list is rejected")
	assert.False(t, run(autoReviewersTestSettings(t, nil)), "one settings block is accepted")

	one := autoReviewersTestSettings(t, nil)
	two := types.ListValueMust(one.ElementType(context.Background()), append(one.Elements(), one.Elements()...))
	assert.True(t, run(two), "two settings blocks are rejected")
}

func TestUnitAutoReviewers_ExpandWithoutSettingsReturnsDiagnostic(t *testing.T) {
	model := autoReviewersPlanModel(t)
	model.Settings = types.ListValueMust(types.ObjectType{AttrTypes: autoReviewersSettingsAttrTypes()}, nil)

	assert.NotPanics(t, func() {
		cfg, _, diags := expandAutoReviewers(context.Background(), &model)
		assert.True(t, diags.HasError(), "expand reports the missing settings block")
		assert.Nil(t, cfg)
	})
}

func TestUnitAutoReviewers_CreateWithoutSettingsDoesNotCallTheAPI(t *testing.T) {
	h := newAutoReviewersHarness(t) // a strict mock: any API call fails the test
	m := autoReviewersPlanModel(t)
	m.Settings = types.ListValueMust(types.ObjectType{AttrTypes: autoReviewersSettingsAttrTypes()}, nil)

	assert.NotPanics(t, func() {
		resp, _ := h.create(t, m)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

// ── policy-037: scope.match_type ─────────────────────────────────────────────

func TestUnitAutoReviewers_MatchTypeValidator(t *testing.T) {
	validators := autoReviewersMatchTypeValidators()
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

func TestUnitAutoReviewers_MatchTypeDefaultsToExact(t *testing.T) {
	resp := &defaults.StringResponse{}
	autoReviewersMatchTypeDefault().DefaultString(context.Background(), defaults.StringRequest{}, resp)
	assert.Equal(t, "Exact", resp.PlanValue.ValueString())
}

func TestUnitAutoReviewers_MatchTypeIsWiredIntoTheSchema(t *testing.T) {
	h := newAutoReviewersHarness(t)
	settings := h.schema.Schema.Blocks["settings"].(schema.ListNestedBlock)
	scope := settings.NestedObject.Blocks["scope"].(schema.ListNestedBlock)
	matchType := scope.NestedObject.Attributes["match_type"].(schema.StringAttribute)
	assert.NotEmpty(t, matchType.Validators, "match_type carries the OneOf validator")
	assert.NotNil(t, matchType.Default, "match_type defaults to Exact")
}

// ── policy-031..034: new attributes, state from the write's own response ─────

func TestUnitAutoReviewers_Create_StateComesFromTheWriteResponse(t *testing.T) {
	h := newAutoReviewersHarness(t)
	written := autoReviewersAPIConfig(406, 1, autoReviewersAPISettings(1, nil))

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)
	// No GetPolicyConfiguration expectation: a read straight after the write can
	// serve the old object, so Create must not issue one.

	resp, got := h.create(t, autoReviewersPlanModel(t))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, sent.IsEnterpriseManaged, "an unset is_enterprise_managed is not sent")
	assert.Equal(t, "406", got.ID.ValueString())
	assert.Equal(t, int64(1), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	assert.False(t, got.IsEnterpriseManaged.ValueBool())
	assert.False(t, got.IsEnterpriseManaged.IsUnknown())
}

func TestUnitAutoReviewers_Create_SendsIsEnterpriseManaged(t *testing.T) {
	h := newAutoReviewersHarness(t)
	written := autoReviewersAPIConfig(407, 1, autoReviewersAPISettings(1, nil))
	written.IsEnterpriseManaged = converter.Bool(true)

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)

	m := autoReviewersPlanModel(t)
	m.IsEnterpriseManaged = types.BoolValue(true)
	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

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

func TestUnitAutoReviewers_Update_RejectsAnUnparsableID(t *testing.T) {
	h := newAutoReviewersHarness(t) // strict mock: no API call may happen
	prior := autoReviewersPlanModel(t)
	prior.ID = types.StringValue("not-a-number")
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, prior), State: h.state(t, prior)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitAutoReviewers_Create_SurfacesAPIError(t *testing.T) {
	h := newAutoReviewersHarness(t)
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := h.create(t, autoReviewersPlanModel(t))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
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

func TestUnitAutoReviewers_Read_RemovesAResourceDeletedOutsideTerraform(t *testing.T) {
	h := newAutoReviewersHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)

	prior := autoReviewersPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "state is removed on 404")
}

func TestUnitAutoReviewers_Read_OtherErrorsAreReturned(t *testing.T) {
	h := newAutoReviewersHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))

	prior := autoReviewersPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a transient error does not drop the resource from state")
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

// ── policy-035: the data source ──────────────────────────────────────────────

type autoReviewersDataHarness struct {
	d      datasource.DataSource
	mock   *azdosdkmocks.MockPolicyClient
	schema datasource.SchemaResponse
}

func newAutoReviewersDataHarness(t *testing.T) autoReviewersDataHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	d := policytest.NewDataSource(autoReviewersSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	h := autoReviewersDataHarness{d: d, mock: mock}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h autoReviewersDataHarness) read(t *testing.T, id, projectID string) (*datasource.ReadResponse, autoReviewersModel) {
	t.Helper()
	cfg := tfsdk.Config{Schema: h.schema.Schema}
	st := tfsdk.State{Schema: h.schema.Schema}
	m := autoReviewersModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(projectID),
		Enabled: types.BoolNull(), Blocking: types.BoolNull(), Revision: types.Int64Null(),
		CreatedBy: types.StringNull(), CreatedDate: types.StringNull(), IsEnterpriseManaged: types.BoolNull(),
		Settings: types.ListNull(types.ObjectType{AttrTypes: autoReviewersSettingsAttrTypes()}),
	}
	require.False(t, st.Set(context.Background(), m).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: st.Raw}}
	h.d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var out autoReviewersModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestUnitAutoReviewersDataSource_ReadsTheConfigurationWithTheResourcesAttributes(t *testing.T) {
	h := newAutoReviewersDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.GetPolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			assert.Equal(t, 406, *a.ConfigurationId)
			assert.Equal(t, autoReviewersTestProject, *a.Project)
			return autoReviewersAPIConfig(406, 3, autoReviewersAPISettings(4, map[string]interface{}{"creatorVoteCounts": true})), nil
		},
	)

	resp, got := h.read(t, "406", autoReviewersTestProject)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "406", got.ID.ValueString())
	assert.True(t, got.Enabled.ValueBool())
	assert.True(t, got.Blocking.ValueBool())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	var settings []autoReviewersSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	require.Len(t, settings, 1)
	assert.Equal(t, int64(4), settings[0].MinimumNumberOfReviewers.ValueInt64())
	assert.True(t, settings[0].SubmitterCanVote.ValueBool())
	assert.Equal(t, "auto", settings[0].Message.ValueString())
	var reviewers []string
	require.False(t, settings[0].AutoReviewerIDs.ElementsAs(context.Background(), &reviewers, false).HasError())
	assert.Equal(t, []string{autoReviewersTestReviewer}, reviewers)
	var scopes []scopeModel
	require.False(t, settings[0].Scope.ElementsAs(context.Background(), &scopes, false).HasError())
	require.Len(t, scopes, 1)
	assert.Equal(t, "Exact", scopes[0].MatchType.ValueString())
}

func TestUnitAutoReviewersDataSource_RejectsAConfigurationOfAnotherType(t *testing.T) {
	h := newAutoReviewersDataHarness(t)
	cfg := autoReviewersAPIConfig(406, 1, autoReviewersAPISettings(1, nil))
	other := uuid.MustParse("0609b952-1397-4640-95ec-e00a01b2c241") // Build
	cfg.Type = &policy.PolicyTypeRef{Id: &other}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)

	resp, _ := h.read(t, "406", autoReviewersTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a required reviewers")
}

func TestUnitAutoReviewersDataSource_NotFoundIsAnError(t *testing.T) {
	h := newAutoReviewersDataHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)
	resp, _ := h.read(t, "406", autoReviewersTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestUnitAutoReviewersDataSource_SoftDeletedIsNotFound(t *testing.T) {
	h := newAutoReviewersDataHarness(t)
	cfg := autoReviewersAPIConfig(406, 1, autoReviewersAPISettings(1, nil))
	cfg.IsDeleted = converter.Bool(true)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)
	resp, _ := h.read(t, "406", autoReviewersTestProject)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitAutoReviewersDataSource_OtherErrorsAreReturnedAndBadIDsRejected(t *testing.T) {
	h := newAutoReviewersDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
	resp, _ := h.read(t, "406", autoReviewersTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")

	resp, _ = h.read(t, "abc", autoReviewersTestProject) // no API call expected
	require.True(t, resp.Diagnostics.HasError())
}
