//go:build all || resource_branchpolicy_status_check

package branch

import (
	"context"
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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// ── typed fixtures: the state of the resource as the tests write it ──────────

type statusCheckModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Blocking            types.Bool   `tfsdk:"blocking"`
	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
	Settings            types.List   `tfsdk:"settings"`
}

type statusCheckSettingsModel struct {
	Name               types.String `tfsdk:"name"`
	Genre              types.String `tfsdk:"genre"`
	AuthorID           types.String `tfsdk:"author_id"`
	InvalidateOnUpdate types.Bool   `tfsdk:"invalidate_on_update"`
	Applicability      types.String `tfsdk:"applicability"`
	FilenamePatterns   types.List   `tfsdk:"filename_patterns"`
	DisplayName        types.String `tfsdk:"display_name"`
	Scope              types.List   `tfsdk:"scope"`
}

func statusCheckSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                 types.StringType,
		"genre":                types.StringType,
		"author_id":            types.StringType,
		"invalidate_on_update": types.BoolType,
		"applicability":        types.StringType,
		"filename_patterns":    types.ListType{ElemType: types.StringType},
		"display_name":         types.StringType,
		"scope":                types.ListType{ElemType: types.ObjectType{AttrTypes: scopeAttrTypes()}},
	}
}

func expandStatusCheck(ctx context.Context, m *statusCheckModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, statusCheckSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenStatusCheck(ctx context.Context, m *statusCheckModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, statusCheckSpec, m, pc, *projectID)
}

const statusCheckTestProject = "11111111-1111-1111-1111-111111111111"

func statusCheckTestStrPtr(s string) *string { return &s }
func statusCheckTestIntPtr(i int) *int       { return &i }
func statusCheckTestBoolPtr(b bool) *bool    { return &b }

func statusCheckTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewStatusCheckResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

// statusCheckTestSettings builds the settings block list of the model.
func statusCheckTestSettings(t *testing.T, name, matchType string) types.List {
	t.Helper()
	ctx := context.Background()
	scope, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: scopeAttrTypes()}, []scopeModel{{
		RepositoryID:  types.StringValue("22222222-2222-2222-2222-222222222222"),
		RepositoryRef: types.StringValue("refs/heads/main"),
		MatchType:     types.StringValue(matchType),
	}})
	require.False(t, d.HasError(), "%v", d)
	patterns, d := types.ListValueFrom(ctx, types.StringType, []string{"*.go"})
	require.False(t, d.HasError(), "%v", d)
	list, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: statusCheckSettingsAttrTypes()}, []statusCheckSettingsModel{{
		Name:               types.StringValue(name),
		Genre:              types.StringValue("g"),
		AuthorID:           types.StringValue(""),
		InvalidateOnUpdate: types.BoolValue(true),
		Applicability:      types.StringValue("conditional"),
		FilenamePatterns:   patterns,
		DisplayName:        types.StringValue("disp"),
		Scope:              scope,
	}})
	require.False(t, d.HasError(), "%v", d)
	return list
}

func statusCheckTestModel(t *testing.T, name string) statusCheckModel {
	t.Helper()
	return statusCheckModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(statusCheckTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		IsEnterpriseManaged: types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
		Settings:            statusCheckTestSettings(t, name, "Exact"),
	}
}

// statusCheckTestAPI is the configuration the service returns after a write.
func statusCheckTestAPI(id, revision int, name string) *policy.PolicyConfiguration {
	typeID := StatusCheck
	return &policy.PolicyConfiguration{
		Id:                  statusCheckTestIntPtr(id),
		Revision:            statusCheckTestIntPtr(revision),
		Type:                &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:           statusCheckTestBoolPtr(true),
		IsBlocking:          statusCheckTestBoolPtr(true),
		IsEnterpriseManaged: statusCheckTestBoolPtr(true),
		CreatedBy:           &webapi.IdentityRef{DisplayName: statusCheckTestStrPtr("Ada Lovelace")},
		CreatedDate:         &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		Settings: map[string]interface{}{
			"statusName":               name,
			"statusGenre":              "g",
			"authorId":                 "",
			"invalidateOnSourceUpdate": true,
			"defaultDisplayName":       "disp",
			"policyApplicability":      float64(1),
			"filenamePatterns":         []interface{}{"*.go"},
			"scope": []interface{}{map[string]interface{}{
				"repositoryId": "22222222-2222-2222-2222-222222222222",
				"refName":      "refs/heads/main",
				"matchKind":    "Exact",
			}},
		},
	}
}

type statusCheckTestHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema schema.Schema
}

func newStatusCheckTestHarness(t *testing.T) statusCheckTestHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	return statusCheckTestHarness{
		r:      policytest.NewResource(statusCheckSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()}),
		mock:   mock,
		schema: statusCheckTestSchema(t),
	}
}

func (h statusCheckTestHarness) state(t *testing.T, m statusCheckModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func TestUnitStatusCheck_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newStatusCheckTestHarness(t)
	// No GetPolicyConfiguration expectation: a read straight after the write
	// can serve the previous revision, so Create must not issue one.
	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return statusCheckTestAPI(41, 1, "ci"), nil
		},
	)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	plan := h.state(t, statusCheckTestModel(t, "ci"))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged, "is_enterprise_managed is sent")

	var got statusCheckModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.EqualValues(t, 1, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

func TestUnitStatusCheck_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newStatusCheckTestHarness(t)
	written := statusCheckTestAPI(41, 2, "renamed")
	// The service stamps createdDate with the time of the write, not of creation.
	written.CreatedDate = &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 45, 0, 0, time.UTC)}
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(written, nil)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	prior := statusCheckTestModel(t, "ci")
	prior.ID = types.StringValue("41")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Ada Lovelace")
	prior.CreatedDate = types.StringValue("2026-12-04T09:30:00Z")
	next := prior
	next.Settings = statusCheckTestSettings(t, "renamed", "Exact")
	next.Revision = types.Int64Unknown()

	plan := h.state(t, next)
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.schema, Raw: plan.Raw},
		State: h.state(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got statusCheckModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Revision.ValueInt64(), "revision comes from the write response")
	assert.Equal(t, "2026-12-04T09:45:00Z", got.CreatedDate.ValueString(), "created_date follows the write response")
	var settings []statusCheckSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	assert.Equal(t, "renamed", settings[0].Name.ValueString())
}

func TestUnitStatusCheck_Read_NotFoundRemovesAndOtherErrorsSurface(t *testing.T) {
	t.Run("404 removes the resource", func(t *testing.T) {
		h := newStatusCheckTestHarness(t)
		code := 404
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		prior := statusCheckTestModel(t, "ci")
		prior.ID = types.StringValue("41")
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "state is removed")
	})
	t.Run("a soft-deleted configuration removes the resource", func(t *testing.T) {
		h := newStatusCheckTestHarness(t)
		deleted := statusCheckTestAPI(41, 3, "ci")
		deleted.IsDeleted = statusCheckTestBoolPtr(true)
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(deleted, nil)
		prior := statusCheckTestModel(t, "ci")
		prior.ID = types.StringValue("41")
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("a 500 is a diagnostic and keeps the state", func(t *testing.T) {
		h := newStatusCheckTestHarness(t)
		code := 500
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		prior := statusCheckTestModel(t, "ci")
		prior.ID = types.StringValue("41")
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestUnitStatusCheck_Read_RoundTripsEnvelopeAndSettings(t *testing.T) {
	h := newStatusCheckTestHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(statusCheckTestAPI(41, 7, "ci"), nil)
	prior := statusCheckTestModel(t, "ci")
	prior.ID = types.StringValue("41")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got statusCheckModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 7, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

// ── policy-057: the settings block must not panic when it is absent ──────────

func TestUnitStatusCheck_Expand_WithoutASettingsBlockIsADiagnostic(t *testing.T) {
	m := statusCheckTestModel(t, "ci")
	m.Settings = types.ListValueMust(types.ObjectType{AttrTypes: statusCheckSettingsAttrTypes()}, nil)
	require.NotPanics(t, func() {
		pc, _, diags := expandStatusCheck(context.Background(), &m)
		assert.Nil(t, pc)
		assert.True(t, diags.HasError())
	})
}

func TestUnitStatusCheck_SettingsBlockAcceptsExactlyOne(t *testing.T) {
	sch := statusCheckTestSchema(t)
	block, ok := sch.Blocks["settings"].(schema.ListNestedBlock)
	require.True(t, ok)
	require.NotEmpty(t, block.Validators)

	elem := types.ObjectType{AttrTypes: statusCheckSettingsAttrTypes()}
	one := statusCheckTestSettings(t, "a", "Exact")
	two := types.ListValueMust(elem, append(one.Elements(), one.Elements()...))
	none := types.ListValueMust(elem, nil)
	absent := types.ListNull(elem)

	run := func(l types.List) bool {
		for _, v := range block.Validators {
			var resp validator.ListResponse
			v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: l}, &resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, run(one))
	assert.False(t, run(none), "no settings block is rejected at validation")
	assert.False(t, run(absent), "an absent settings block (null in the config) is rejected at validation")
	assert.False(t, run(two), "a second settings block is rejected at validation")
}

// ── policy-058: scope.match_type ─────────────────────────────────────────────

func TestUnitStatusCheck_ScopeMatchType_ValidatorAndDefault(t *testing.T) {
	sch := statusCheckTestSchema(t)
	block := sch.Blocks["settings"].(schema.ListNestedBlock)
	scope := block.NestedObject.Blocks["scope"].(schema.ListNestedBlock)
	attr := scope.NestedObject.Attributes["match_type"].(schema.StringAttribute)

	check := func(v string) bool {
		for _, val := range attr.Validators {
			var resp validator.StringResponse
			val.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v)}, &resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	for _, ok := range []string{"Exact", "Prefix", "DefaultBranch"} {
		assert.True(t, check(ok), ok)
	}
	for _, bad := range []string{"", "exact", "prefix", "Branch", "Regex", "Exact "} {
		assert.False(t, check(bad), "%q", bad)
	}

	require.NotNil(t, attr.Default, "match_type defaults to Exact")
	var def defaults.StringResponse
	attr.Default.DefaultString(context.Background(), defaults.StringRequest{}, &def)
	assert.Equal(t, "Exact", def.PlanValue.ValueString())
}

// ── policy-102 and policy-114: flatten reports unexpected types ──────────────

func TestUnitStatusCheck_Flatten_UnexpectedSettingTypesAreDiagnostics(t *testing.T) {
	cases := map[string]struct {
		key   string
		value interface{}
	}{
		"policyApplicability as a string":  {"policyApplicability", "conditional"},
		"policyApplicability as an object": {"policyApplicability", map[string]interface{}{"x": 1}},
		"policyApplicability as a bool":    {"policyApplicability", true},
		"filenamePatterns as a string":     {"filenamePatterns", "*.go"},
		"filenamePatterns as a number":     {"filenamePatterns", float64(3)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			pc := statusCheckTestAPI(41, 1, "ci")
			pc.Settings.(map[string]interface{})[tc.key] = tc.value
			var m statusCheckModel
			project := statusCheckTestProject
			require.NotPanics(t, func() {
				diags := flattenStatusCheck(context.Background(), &m, pc, &project)
				assert.True(t, diags.HasError(), "an unexpected %s type is reported, not hidden", tc.key)
			})
		})
	}
}

func TestUnitStatusCheck_Flatten_AcceptsTheDocumentedTypes(t *testing.T) {
	cases := map[string]struct {
		applic interface{}
		want   string
	}{
		"absent":      {nil, "default"},
		"zero":        {float64(0), "default"},
		"conditional": {float64(1), "conditional"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			pc := statusCheckTestAPI(41, 1, "ci")
			settings := pc.Settings.(map[string]interface{})
			if tc.applic == nil {
				delete(settings, "policyApplicability")
			} else {
				settings["policyApplicability"] = tc.applic
			}
			delete(settings, "filenamePatterns")
			var m statusCheckModel
			project := statusCheckTestProject
			diags := flattenStatusCheck(context.Background(), &m, pc, &project)
			require.False(t, diags.HasError(), "%v", diags)
			var got []statusCheckSettingsModel
			require.False(t, m.Settings.ElementsAs(context.Background(), &got, false).HasError())
			assert.Equal(t, tc.want, got[0].Applicability.ValueString())
			assert.Empty(t, got[0].FilenamePatterns.Elements())
		})
	}
}

// ── policy-056: the data source ──────────────────────────────────────────────

func TestUnitStatusCheckDataSource_DecodesTheSameAttributesAsTheResource(t *testing.T) {
	model, diags := statusCheckDataModelFromAPI(context.Background(), statusCheckTestAPI(41, 5, "ci"), statusCheckTestProject, 41)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "41", model.ID.ValueString())
	assert.EqualValues(t, 41, model.PolicyID.ValueInt64())
	assert.True(t, model.Enabled.ValueBool())
	assert.True(t, model.Blocking.ValueBool())
	assert.True(t, model.IsEnterpriseManaged.ValueBool())
	assert.EqualValues(t, 5, model.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", model.CreatedBy.ValueString())
	var settings []statusCheckSettingsModel
	require.False(t, model.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	require.Len(t, settings, 1)
	assert.Equal(t, "ci", settings[0].Name.ValueString())
	assert.Equal(t, "conditional", settings[0].Applicability.ValueString())
}

func TestUnitStatusCheckDataSource_RefusesOtherPolicyTypesAndDeletedConfigurations(t *testing.T) {
	other := statusCheckTestAPI(41, 1, "ci")
	otherType := uuid.MustParse("fa4e907d-c16b-4a4c-9dfa-4906e5d171dd")
	other.Type = &policy.PolicyTypeRef{Id: &otherType}
	untyped := statusCheckTestAPI(41, 1, "ci")
	untyped.Type = nil
	deleted := statusCheckTestAPI(41, 1, "ci")
	deleted.IsDeleted = statusCheckTestBoolPtr(true)

	for name, pc := range map[string]*policy.PolicyConfiguration{
		"another policy type": other, "no type": untyped, "deleted": deleted, "nil": nil,
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := statusCheckDataModelFromAPI(context.Background(), pc, statusCheckTestProject, 41)
			assert.True(t, diags.HasError())
		})
	}
}

func TestUnitStatusCheckDataSource_SchemaMatchesTheModel(t *testing.T) {
	var sresp datasource.SchemaResponse
	NewStatusCheckDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	st := tfsdk.State{Schema: sresp.Schema}
	model, diags := statusCheckDataModelFromAPI(context.Background(), statusCheckTestAPI(41, 1, "ci"), statusCheckTestProject, 41)
	require.False(t, diags.HasError(), "%v", diags)
	require.False(t, st.Set(context.Background(), &model).HasError(), "the decoded model fits the data source schema")
}

func TestUnitStatusCheck_Create_ServiceReturnsNoIDKeepsItsDiagnostic(t *testing.T) {
	h := newStatusCheckTestHarness(t)
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(&policy.PolicyConfiguration{}, nil)

	plan := h.state(t, statusCheckTestModel(t, "ci"))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error creating branch policy status check", resp.Diagnostics.Errors()[0].Summary())
	assert.Equal(t, "the service returned no policy configuration id", resp.Diagnostics.Errors()[0].Detail())
}
