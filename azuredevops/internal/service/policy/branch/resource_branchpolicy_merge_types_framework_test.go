//go:build all || resource_branchpolicy_merge_types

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
	mergeTypesTestProject = "6ddb680c-093d-4953-9561-2266eb7af800"
	mergeTypesTestRepo    = "11111111-2222-3333-4444-555555555555"
)

// ── typed fixtures: the state of the resource as the tests write it ──────────

type mergeTypesModel struct {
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

type mergeTypesSettingsModel struct {
	AllowSquash               types.Bool `tfsdk:"allow_squash"`
	AllowRebaseAndFastForward types.Bool `tfsdk:"allow_rebase_and_fast_forward"`
	AllowBasicNoFastForward   types.Bool `tfsdk:"allow_basic_no_fast_forward"`
	AllowRebaseWithMerge      types.Bool `tfsdk:"allow_rebase_with_merge"`
	Scope                     types.List `tfsdk:"scope"`
}

func mergeTypesSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"allow_squash":                  types.BoolType,
		"allow_rebase_and_fast_forward": types.BoolType,
		"allow_basic_no_fast_forward":   types.BoolType,
		"allow_rebase_with_merge":       types.BoolType,
		"scope":                         types.ListType{ElemType: types.ObjectType{AttrTypes: scopeAttrTypes()}},
	}
}

func expandMergeTypes(ctx context.Context, m *mergeTypesModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, mergeTypesSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenMergeTypes(ctx context.Context, m *mergeTypesModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, mergeTypesSpec, m, pc, *projectID)
}

func mergeTypesMatchTypeValidators() []validator.String {
	return policytest.MatchTypeAttribute(mergeTypesSpec).Validators
}

func mergeTypesMatchTypeDefault() defaults.String {
	return policytest.MatchTypeAttribute(mergeTypesSpec).Default
}

// ── harness ──────────────────────────────────────────────────────────────────

type mergeTypesHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema resource.SchemaResponse
}

func newMergeTypesHarness(t *testing.T) mergeTypesHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	r := policytest.NewResource(mergeTypesSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	h := mergeTypesHarness{r: r, mock: mock}
	r.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h mergeTypesHarness) plan(t *testing.T, m mergeTypesModel) tfsdk.Plan {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: st.Raw}
}

func (h mergeTypesHarness) state(t *testing.T, m mergeTypesModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func mergeTypesTestSettings(t *testing.T, mutate func(*mergeTypesSettingsModel)) types.List {
	t.Helper()
	scope, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: scopeAttrTypes()}, []scopeModel{{
		RepositoryID:  types.StringValue(mergeTypesTestRepo),
		RepositoryRef: types.StringValue("refs/heads/release"),
		MatchType:     types.StringValue("Exact"),
	}})
	require.False(t, diags.HasError())
	s := mergeTypesSettingsModel{
		AllowSquash:               types.BoolValue(true),
		AllowRebaseAndFastForward: types.BoolValue(false),
		AllowBasicNoFastForward:   types.BoolValue(false),
		AllowRebaseWithMerge:      types.BoolValue(false),
		Scope:                     scope,
	}
	if mutate != nil {
		mutate(&s)
	}
	list, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: mergeTypesSettingsAttrTypes()}, []mergeTypesSettingsModel{s})
	require.False(t, diags.HasError())
	return list
}

// mergeTypesPlanModel is what Terraform hands Create: configured fields known,
// the server-computed ones unknown.
func mergeTypesPlanModel(t *testing.T) mergeTypesModel {
	t.Helper()
	return mergeTypesModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(mergeTypesTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
		IsEnterpriseManaged: types.BoolUnknown(),
		Settings:            mergeTypesTestSettings(t, nil),
	}
}

func mergeTypesAPIConfig(id, revision int, settings map[string]interface{}) *policy.PolicyConfiguration {
	typeID := MergeTypes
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

func mergeTypesAPISettings(extra map[string]interface{}) map[string]interface{} {
	s := map[string]interface{}{
		"allowSquash":        true,
		"allowRebase":        false,
		"allowNoFastForward": false,
		"allowRebaseMerge":   false,
		"scope": []interface{}{map[string]interface{}{
			"repositoryId": mergeTypesTestRepo, "refName": "refs/heads/release", "matchKind": "Exact",
		}},
	}
	for k, v := range extra {
		s[k] = v
	}
	return s
}

func (h mergeTypesHarness) create(t *testing.T, m mergeTypesModel) (*resource.CreateResponse, mergeTypesModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out mergeTypesModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// ── policy-050: the settings block ──────────────────────────────────────────

func TestUnitMergeTypes_SettingsBlockRequiresExactlyOne(t *testing.T) {
	h := newMergeTypesHarness(t)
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

	elem := types.ObjectType{AttrTypes: mergeTypesSettingsAttrTypes()}
	assert.True(t, run(types.ListNull(elem)), "an omitted settings block is rejected at validation, not a panic in Create")
	assert.True(t, run(types.ListValueMust(elem, nil)), "an empty settings list is rejected")
	assert.False(t, run(mergeTypesTestSettings(t, nil)), "one settings block is accepted")

	one := mergeTypesTestSettings(t, nil)
	two := types.ListValueMust(one.ElementType(context.Background()), append(one.Elements(), one.Elements()...))
	assert.True(t, run(two), "two settings blocks are rejected")
}

func TestUnitMergeTypes_ExpandWithoutSettingsReturnsDiagnostic(t *testing.T) {
	model := mergeTypesPlanModel(t)
	model.Settings = types.ListValueMust(types.ObjectType{AttrTypes: mergeTypesSettingsAttrTypes()}, nil)

	assert.NotPanics(t, func() {
		cfg, _, diags := expandMergeTypes(context.Background(), &model)
		assert.True(t, diags.HasError(), "expand reports the missing settings block")
		assert.Nil(t, cfg)
	})
}

func TestUnitMergeTypes_CreateWithoutSettingsDoesNotCallTheAPI(t *testing.T) {
	h := newMergeTypesHarness(t) // a strict mock: any API call fails the test
	m := mergeTypesPlanModel(t)
	m.Settings = types.ListValueMust(types.ObjectType{AttrTypes: mergeTypesSettingsAttrTypes()}, nil)

	assert.NotPanics(t, func() {
		resp, _ := h.create(t, m)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

// ── policy-051: scope.match_type ─────────────────────────────────────────────

func TestUnitMergeTypes_MatchTypeValidator(t *testing.T) {
	validators := mergeTypesMatchTypeValidators()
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

func TestUnitMergeTypes_MatchTypeDefaultsToExact(t *testing.T) {
	resp := &defaults.StringResponse{}
	mergeTypesMatchTypeDefault().DefaultString(context.Background(), defaults.StringRequest{}, resp)
	assert.Equal(t, "Exact", resp.PlanValue.ValueString())
}

func TestUnitMergeTypes_SchemaWiresTheMatchTypeValidatorAndDefault(t *testing.T) {
	h := newMergeTypesHarness(t)
	settings := h.schema.Schema.Blocks["settings"].(schema.ListNestedBlock)
	scope := settings.NestedObject.Blocks["scope"].(schema.ListNestedBlock)
	matchType := scope.NestedObject.Attributes["match_type"].(schema.StringAttribute)
	assert.NotEmpty(t, matchType.Validators, "match_type carries the OneOf validator")
	assert.NotNil(t, matchType.Default, "match_type defaults")
}

// ── policy-045..048: new attributes, state from the write's own response ─────

func TestUnitMergeTypes_Create_StateComesFromTheWriteResponse(t *testing.T) {
	h := newMergeTypesHarness(t)
	written := mergeTypesAPIConfig(406, 1, mergeTypesAPISettings(nil))

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)
	// No GetPolicyConfiguration expectation: a read straight after the write can
	// serve the old object, so Create must not issue one.

	resp, got := h.create(t, mergeTypesPlanModel(t))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, sent.IsEnterpriseManaged, "an unset is_enterprise_managed is not sent")
	assert.Equal(t, "406", got.ID.ValueString())
	assert.Equal(t, int64(1), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	assert.False(t, got.IsEnterpriseManaged.ValueBool())
	assert.False(t, got.IsEnterpriseManaged.IsUnknown())
}

func TestUnitMergeTypes_Create_SendsIsEnterpriseManaged(t *testing.T) {
	h := newMergeTypesHarness(t)
	written := mergeTypesAPIConfig(407, 1, mergeTypesAPISettings(nil))
	written.IsEnterpriseManaged = converter.Bool(true)

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)

	m := mergeTypesPlanModel(t)
	m.IsEnterpriseManaged = types.BoolValue(true)
	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

func TestUnitMergeTypes_Update_StateComesFromTheWriteResponse(t *testing.T) {
	h := newMergeTypesHarness(t)
	written := mergeTypesAPIConfig(406, 2, mergeTypesAPISettings(map[string]interface{}{"allowRebase": true}))

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			assert.Equal(t, 406, *a.ConfigurationId)
			return written, nil
		},
	)
	// A GET here would return revision 1 / allowRebase=false (the service is
	// eventually consistent after a write); the mock has no Get expectation, so
	// Update must not read.

	prior := mergeTypesPlanModel(t)
	prior.ID = types.StringValue("406")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Test Creator")
	prior.CreatedDate = types.StringValue("2026-12-04T09:26:02.3743149Z")
	prior.IsEnterpriseManaged = types.BoolValue(false)

	plan := prior
	plan.Revision = types.Int64Unknown()
	plan.Settings = mergeTypesTestSettings(t, func(s *mergeTypesSettingsModel) { s.AllowRebaseAndFastForward = types.BoolValue(true) })

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got mergeTypesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(2), got.Revision.ValueInt64(), "the new revision comes from the PUT response")
	assert.Equal(t, true, sent.Settings.(map[string]interface{})["allowRebase"])
	var settings []mergeTypesSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	assert.True(t, settings[0].AllowRebaseAndFastForward.ValueBool())
}

func TestUnitMergeTypes_Update_RejectsAnUnparsableID(t *testing.T) {
	h := newMergeTypesHarness(t)
	prior := mergeTypesPlanModel(t)
	prior.ID = types.StringValue("not-a-number")
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, prior), State: h.state(t, prior)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitMergeTypes_Create_SurfacesAPIError(t *testing.T) {
	h := newMergeTypesHarness(t)
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := h.create(t, mergeTypesPlanModel(t))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitMergeTypes_Read_RemovesAResourceDeletedOutsideTerraform(t *testing.T) {
	h := newMergeTypesHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)

	prior := mergeTypesPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "state is removed on 404")
}

func TestUnitMergeTypes_Read_OtherErrorsAreReturned(t *testing.T) {
	h := newMergeTypesHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))

	prior := mergeTypesPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a transient error does not drop the resource from state")
}

func TestUnitMergeTypes_ExpandSendsTheMergeStrategyKeys(t *testing.T) {
	m := mergeTypesPlanModel(t)
	m.Settings = mergeTypesTestSettings(t, func(s *mergeTypesSettingsModel) {
		s.AllowBasicNoFastForward = types.BoolValue(true)
		s.AllowRebaseWithMerge = types.BoolValue(true)
	})
	cfg, _, diags := expandMergeTypes(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	settings := cfg.Settings.(map[string]interface{})
	assert.Equal(t, true, settings["allowSquash"])
	assert.Equal(t, false, settings["allowRebase"])
	assert.Equal(t, true, settings["allowNoFastForward"])
	assert.Equal(t, true, settings["allowRebaseMerge"])
}

// ── policy-049: the data source ──────────────────────────────────────────────

type mergeTypesDataHarness struct {
	d      datasource.DataSource
	mock   *azdosdkmocks.MockPolicyClient
	schema datasource.SchemaResponse
}

func newMergeTypesDataHarness(t *testing.T) mergeTypesDataHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	d := policytest.NewDataSource(mergeTypesSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	h := mergeTypesDataHarness{d: d, mock: mock}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h mergeTypesDataHarness) read(t *testing.T, id, projectID string) (*datasource.ReadResponse, mergeTypesModel) {
	t.Helper()
	cfg := tfsdk.Config{Schema: h.schema.Schema}
	st := tfsdk.State{Schema: h.schema.Schema}
	m := mergeTypesModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(projectID),
		Enabled: types.BoolNull(), Blocking: types.BoolNull(), Revision: types.Int64Null(),
		CreatedBy: types.StringNull(), CreatedDate: types.StringNull(), IsEnterpriseManaged: types.BoolNull(),
		Settings: types.ListNull(types.ObjectType{AttrTypes: mergeTypesSettingsAttrTypes()}),
	}
	require.False(t, st.Set(context.Background(), m).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: st.Raw}}
	h.d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var out mergeTypesModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestUnitMergeTypesDataSource_ReadsTheConfigurationWithTheResourcesAttributes(t *testing.T) {
	h := newMergeTypesDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.GetPolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			assert.Equal(t, 406, *a.ConfigurationId)
			assert.Equal(t, mergeTypesTestProject, *a.Project)
			return mergeTypesAPIConfig(406, 3, mergeTypesAPISettings(map[string]interface{}{"allowNoFastForward": true})), nil
		},
	)

	resp, got := h.read(t, "406", mergeTypesTestProject)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "406", got.ID.ValueString())
	assert.True(t, got.Enabled.ValueBool())
	assert.True(t, got.Blocking.ValueBool())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	var settings []mergeTypesSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	require.Len(t, settings, 1)
	assert.True(t, settings[0].AllowSquash.ValueBool())
	assert.True(t, settings[0].AllowBasicNoFastForward.ValueBool())
	var scopes []scopeModel
	require.False(t, settings[0].Scope.ElementsAs(context.Background(), &scopes, false).HasError())
	require.Len(t, scopes, 1)
	assert.Equal(t, "Exact", scopes[0].MatchType.ValueString())
}

func TestUnitMergeTypesDataSource_RejectsAConfigurationOfAnotherType(t *testing.T) {
	h := newMergeTypesDataHarness(t)
	cfg := mergeTypesAPIConfig(406, 1, mergeTypesAPISettings(nil))
	other := uuid.MustParse("0609b952-1397-4640-95ec-e00a01b2c241") // Build
	cfg.Type = &policy.PolicyTypeRef{Id: &other}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)

	resp, _ := h.read(t, "406", mergeTypesTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a merge types policy")
}

func TestUnitMergeTypesDataSource_NotFoundIsAnError(t *testing.T) {
	h := newMergeTypesDataHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)
	resp, _ := h.read(t, "406", mergeTypesTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestUnitMergeTypesDataSource_SoftDeletedIsNotFound(t *testing.T) {
	h := newMergeTypesDataHarness(t)
	cfg := mergeTypesAPIConfig(406, 1, mergeTypesAPISettings(nil))
	cfg.IsDeleted = converter.Bool(true)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)
	resp, _ := h.read(t, "406", mergeTypesTestProject)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitMergeTypesDataSource_OtherErrorsAreReturnedAndBadIDsRejected(t *testing.T) {
	h := newMergeTypesDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
	resp, _ := h.read(t, "406", mergeTypesTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")

	resp, _ = h.read(t, "abc", mergeTypesTestProject) // no API call expected
	require.True(t, resp.Diagnostics.HasError())
}
