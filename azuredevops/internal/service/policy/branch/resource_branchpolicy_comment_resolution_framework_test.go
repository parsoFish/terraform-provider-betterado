//go:build all || resource_branchpolicy_comment_resolution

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
	commentResolutionTestProject = "6ddb680c-093d-4953-9561-2266eb7af800"
	commentResolutionTestRepo    = "11111111-2222-3333-4444-555555555555"
)

// ── typed fixtures: the state of the resource as the tests write it ──────────

type commentResolutionModel struct {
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

type commentResolutionSettingsModel struct {
	Scope types.List `tfsdk:"scope"`
}

func commentResolutionSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"scope": types.ListType{ElemType: types.ObjectType{AttrTypes: scopeAttrTypes()}},
	}
}

func expandCommentResolution(ctx context.Context, m *commentResolutionModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, commentResolutionSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenCommentResolution(ctx context.Context, m *commentResolutionModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, commentResolutionSpec, m, pc, *projectID)
}

func commentResolutionMatchTypeValidators() []validator.String {
	return policytest.MatchTypeAttribute(commentResolutionSpec).Validators
}

func commentResolutionMatchTypeDefault() defaults.String {
	return policytest.MatchTypeAttribute(commentResolutionSpec).Default
}

// ── harness ──────────────────────────────────────────────────────────────────

type commentResolutionHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema resource.SchemaResponse
}

func newCommentResolutionHarness(t *testing.T) commentResolutionHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	r := policytest.NewResource(commentResolutionSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	h := commentResolutionHarness{r: r, mock: mock}
	r.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h commentResolutionHarness) plan(t *testing.T, m commentResolutionModel) tfsdk.Plan {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: st.Raw}
}

func (h commentResolutionHarness) state(t *testing.T, m commentResolutionModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func commentResolutionTestSettings(t *testing.T) types.List {
	t.Helper()
	scope, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: scopeAttrTypes()}, []scopeModel{{
		RepositoryID:  types.StringValue(commentResolutionTestRepo),
		RepositoryRef: types.StringValue("refs/heads/release"),
		MatchType:     types.StringValue("Exact"),
	}})
	require.False(t, diags.HasError())
	list, diags := types.ListValueFrom(context.Background(),
		types.ObjectType{AttrTypes: commentResolutionSettingsAttrTypes()},
		[]commentResolutionSettingsModel{{Scope: scope}})
	require.False(t, diags.HasError())
	return list
}

func commentResolutionEmptySettings() types.List {
	return types.ListValueMust(types.ObjectType{AttrTypes: commentResolutionSettingsAttrTypes()}, nil)
}

// commentResolutionPlanModel is what Terraform hands Create: configured fields
// known, the server-computed ones unknown.
func commentResolutionPlanModel(t *testing.T) commentResolutionModel {
	t.Helper()
	return commentResolutionModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(commentResolutionTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
		IsEnterpriseManaged: types.BoolUnknown(),
		Settings:            commentResolutionTestSettings(t),
	}
}

func commentResolutionAPIConfig(id, revision int) *policy.PolicyConfiguration {
	typeID := CommentResolution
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
		Settings: map[string]interface{}{
			"scope": []interface{}{map[string]interface{}{
				"repositoryId": commentResolutionTestRepo, "refName": "refs/heads/release", "matchKind": "Exact",
			}},
		},
	}
}

func (h commentResolutionHarness) create(t *testing.T, m commentResolutionModel) (*resource.CreateResponse, commentResolutionModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out commentResolutionModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// ── policy-043: the settings block ──────────────────────────────────────────

func TestUnitCommentResolution_SettingsBlockRequiresExactlyOne(t *testing.T) {
	h := newCommentResolutionHarness(t)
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

	elem := types.ObjectType{AttrTypes: commentResolutionSettingsAttrTypes()}
	assert.True(t, run(types.ListNull(elem)), "an omitted settings block is rejected at validation, not a panic in Create")
	assert.True(t, run(commentResolutionEmptySettings()), "an empty settings list is rejected")
	assert.False(t, run(commentResolutionTestSettings(t)), "one settings block is accepted")

	one := commentResolutionTestSettings(t)
	two := types.ListValueMust(one.ElementType(context.Background()), append(one.Elements(), one.Elements()...))
	assert.True(t, run(two), "two settings blocks are rejected")
}

func TestUnitCommentResolution_ExpandWithoutSettingsReturnsDiagnostic(t *testing.T) {
	model := commentResolutionPlanModel(t)
	model.Settings = commentResolutionEmptySettings()

	assert.NotPanics(t, func() {
		cfg, _, diags := expandCommentResolution(context.Background(), &model)
		assert.True(t, diags.HasError(), "expand reports the missing settings block")
		assert.Nil(t, cfg)
	})
}

func TestUnitCommentResolution_CreateWithoutSettingsDoesNotCallTheAPI(t *testing.T) {
	h := newCommentResolutionHarness(t) // a strict mock: any API call fails the test
	m := commentResolutionPlanModel(t)
	m.Settings = commentResolutionEmptySettings()

	assert.NotPanics(t, func() {
		resp, _ := h.create(t, m)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

// ── policy-044: scope.match_type ─────────────────────────────────────────────

func TestUnitCommentResolution_MatchTypeValidator(t *testing.T) {
	validators := commentResolutionMatchTypeValidators()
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

func TestUnitCommentResolution_MatchTypeDefaultsToExact(t *testing.T) {
	resp := &defaults.StringResponse{}
	commentResolutionMatchTypeDefault().DefaultString(context.Background(), defaults.StringRequest{}, resp)
	assert.Equal(t, "Exact", resp.PlanValue.ValueString())
}

func TestUnitCommentResolution_SchemaWiresTheMatchTypeValidatorAndDefault(t *testing.T) {
	h := newCommentResolutionHarness(t)
	scope := h.schema.Schema.Blocks["settings"].(schema.ListNestedBlock).NestedObject.Blocks["scope"].(schema.ListNestedBlock)
	attr, ok := scope.NestedObject.Attributes["match_type"].(schema.StringAttribute)
	require.True(t, ok)
	assert.NotEmpty(t, attr.Validators, "match_type carries the OneOf validator")
	assert.NotNil(t, attr.Default, "match_type defaults to Exact")
}

// ── policy-038..041: new attributes, state from the write's own response ─────

func TestUnitCommentResolution_Create_StateComesFromTheWriteResponse(t *testing.T) {
	h := newCommentResolutionHarness(t)
	written := commentResolutionAPIConfig(406, 1)

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)
	// No GetPolicyConfiguration expectation: a read straight after the write can
	// serve the old object, so Create must not issue one.

	resp, got := h.create(t, commentResolutionPlanModel(t))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, sent.IsEnterpriseManaged, "an unset is_enterprise_managed is not sent")
	assert.Equal(t, "406", got.ID.ValueString())
	assert.Equal(t, int64(1), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	assert.False(t, got.IsEnterpriseManaged.ValueBool())
	assert.False(t, got.IsEnterpriseManaged.IsUnknown())
}

func TestUnitCommentResolution_Create_SendsIsEnterpriseManaged(t *testing.T) {
	h := newCommentResolutionHarness(t)
	written := commentResolutionAPIConfig(407, 1)
	written.IsEnterpriseManaged = converter.Bool(true)

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)

	m := commentResolutionPlanModel(t)
	m.IsEnterpriseManaged = types.BoolValue(true)
	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

func TestUnitCommentResolution_Update_StateComesFromTheWriteResponse(t *testing.T) {
	h := newCommentResolutionHarness(t)
	written := commentResolutionAPIConfig(406, 2)
	written.IsEnabled = converter.Bool(false)

	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			assert.Equal(t, 406, *a.ConfigurationId)
			assert.False(t, *a.Configuration.IsEnabled)
			return written, nil
		},
	)
	// A GET here would return revision 1 / enabled (the service is eventually
	// consistent after a write); the mock has no Get expectation, so Update must not read.

	prior := commentResolutionPlanModel(t)
	prior.ID = types.StringValue("406")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Test Creator")
	prior.CreatedDate = types.StringValue("2026-12-04T09:26:02.3743149Z")
	prior.IsEnterpriseManaged = types.BoolValue(false)

	plan := prior
	plan.ID = types.StringUnknown()
	plan.Revision = types.Int64Unknown()
	plan.Enabled = types.BoolValue(false)

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got commentResolutionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(2), got.Revision.ValueInt64(), "the new revision comes from the PUT response")
	assert.False(t, got.Enabled.ValueBool())
	assert.Equal(t, "406", got.ID.ValueString())
}

func TestUnitCommentResolution_Update_SendsAChangedIsEnterpriseManaged(t *testing.T) {
	h := newCommentResolutionHarness(t)
	written := commentResolutionAPIConfig(408, 2)
	written.IsEnterpriseManaged = converter.Bool(false)

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)

	prior := commentResolutionPlanModel(t)
	prior.ID = types.StringValue("408")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Test Creator")
	prior.CreatedDate = types.StringValue("2026-12-04T09:26:02.3743149Z")
	prior.IsEnterpriseManaged = types.BoolValue(true)

	plan := prior
	plan.ID = types.StringUnknown()
	plan.Revision = types.Int64Unknown()
	plan.IsEnterpriseManaged = types.BoolValue(false)

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.IsEnterpriseManaged, "a changed is_enterprise_managed is sent")
	assert.False(t, *sent.IsEnterpriseManaged)

	var got commentResolutionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.IsEnterpriseManaged.ValueBool())
	assert.Equal(t, int64(2), got.Revision.ValueInt64())
}

func TestUnitCommentResolution_Update_RejectsAnUnparsableID(t *testing.T) {
	h := newCommentResolutionHarness(t)
	prior := commentResolutionPlanModel(t)
	prior.ID = types.StringValue("not-a-number")
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, prior), State: h.state(t, prior)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitCommentResolution_Create_SurfacesAPIError(t *testing.T) {
	h := newCommentResolutionHarness(t)
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := h.create(t, commentResolutionPlanModel(t))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitCommentResolution_Read_RemovesAResourceDeletedOutsideTerraform(t *testing.T) {
	h := newCommentResolutionHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)

	prior := commentResolutionPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "state is removed on 404")
}

func TestUnitCommentResolution_Read_OtherErrorsAreReturned(t *testing.T) {
	h := newCommentResolutionHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))

	prior := commentResolutionPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a transient error does not drop the resource from state")
}

// ── policy-042: the data source ──────────────────────────────────────────────

type commentResolutionDataHarness struct {
	d      datasource.DataSource
	mock   *azdosdkmocks.MockPolicyClient
	schema datasource.SchemaResponse
}

func newCommentResolutionDataHarness(t *testing.T) commentResolutionDataHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	d := policytest.NewDataSource(commentResolutionSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	h := commentResolutionDataHarness{d: d, mock: mock}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h commentResolutionDataHarness) read(t *testing.T, id, projectID string) (*datasource.ReadResponse, commentResolutionModel) {
	t.Helper()
	cfg := tfsdk.Config{Schema: h.schema.Schema}
	st := tfsdk.State{Schema: h.schema.Schema}
	m := commentResolutionModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(projectID),
		Enabled: types.BoolNull(), Blocking: types.BoolNull(), Revision: types.Int64Null(),
		CreatedBy: types.StringNull(), CreatedDate: types.StringNull(), IsEnterpriseManaged: types.BoolNull(),
		Settings: types.ListNull(types.ObjectType{AttrTypes: commentResolutionSettingsAttrTypes()}),
	}
	require.False(t, st.Set(context.Background(), m).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: st.Raw}}
	h.d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var out commentResolutionModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestUnitCommentResolutionDataSource_ReadsTheConfigurationWithTheResourcesAttributes(t *testing.T) {
	h := newCommentResolutionDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.GetPolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			assert.Equal(t, 406, *a.ConfigurationId)
			assert.Equal(t, commentResolutionTestProject, *a.Project)
			return commentResolutionAPIConfig(406, 3), nil
		},
	)

	resp, got := h.read(t, "406", commentResolutionTestProject)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "406", got.ID.ValueString())
	assert.True(t, got.Enabled.ValueBool())
	assert.True(t, got.Blocking.ValueBool())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	var settings []commentResolutionSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	require.Len(t, settings, 1)
	var scopes []scopeModel
	require.False(t, settings[0].Scope.ElementsAs(context.Background(), &scopes, false).HasError())
	require.Len(t, scopes, 1)
	assert.Equal(t, commentResolutionTestRepo, scopes[0].RepositoryID.ValueString())
	assert.Equal(t, "refs/heads/release", scopes[0].RepositoryRef.ValueString())
	assert.Equal(t, "Exact", scopes[0].MatchType.ValueString())
}

func TestUnitCommentResolutionDataSource_RejectsAConfigurationOfAnotherType(t *testing.T) {
	h := newCommentResolutionDataHarness(t)
	cfg := commentResolutionAPIConfig(406, 1)
	other := uuid.MustParse("0609b952-1397-4640-95ec-e00a01b2c241") // Build
	cfg.Type = &policy.PolicyTypeRef{Id: &other}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)

	resp, _ := h.read(t, "406", commentResolutionTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a comment requirements policy")
}

func TestUnitCommentResolutionDataSource_NotFoundIsAnError(t *testing.T) {
	h := newCommentResolutionDataHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)
	resp, _ := h.read(t, "406", commentResolutionTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestUnitCommentResolutionDataSource_SoftDeletedIsNotFound(t *testing.T) {
	h := newCommentResolutionDataHarness(t)
	cfg := commentResolutionAPIConfig(406, 1)
	cfg.IsDeleted = converter.Bool(true)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)
	resp, _ := h.read(t, "406", commentResolutionTestProject)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitCommentResolutionDataSource_OtherErrorsAreReturnedAndBadIDsRejected(t *testing.T) {
	h := newCommentResolutionDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
	resp, _ := h.read(t, "406", commentResolutionTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")

	resp, _ = h.read(t, "abc", commentResolutionTestProject) // no API call expected
	require.True(t, resp.Diagnostics.HasError())
}
