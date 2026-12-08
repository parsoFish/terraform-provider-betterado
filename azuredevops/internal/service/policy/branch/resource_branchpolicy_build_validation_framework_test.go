//go:build all || resource_branchpolicy_build_validation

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
	buildValidationTestProject = "6ddb680c-093d-4953-9561-2266eb7af800"
	buildValidationTestRepo    = "11111111-2222-3333-4444-555555555555"
)

// ── typed fixtures: the state of the resource as the tests write it ──────────

type buildValidationModel struct {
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

type buildValidationSettingsModel struct {
	BuildDefinitionID       types.Int64  `tfsdk:"build_definition_id"`
	DisplayName             types.String `tfsdk:"display_name"`
	ManualQueueOnly         types.Bool   `tfsdk:"manual_queue_only"`
	QueueOnSourceUpdateOnly types.Bool   `tfsdk:"queue_on_source_update_only"`
	ValidDuration           types.Int64  `tfsdk:"valid_duration"`
	FilenamePatterns        types.List   `tfsdk:"filename_patterns"`
	Scope                   types.List   `tfsdk:"scope"`
}

func buildValidationSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"build_definition_id":         types.Int64Type,
		"display_name":                types.StringType,
		"manual_queue_only":           types.BoolType,
		"queue_on_source_update_only": types.BoolType,
		"valid_duration":              types.Int64Type,
		"filename_patterns":           types.ListType{ElemType: types.StringType},
		"scope":                       types.ListType{ElemType: types.ObjectType{AttrTypes: scopeAttrTypes()}},
	}
}

func expandBuildValidation(ctx context.Context, m *buildValidationModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, buildValidationSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenBuildValidation(ctx context.Context, m *buildValidationModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, buildValidationSpec, m, pc, *projectID)
}

func buildValidationMatchTypeValidators() []validator.String {
	return policytest.MatchTypeAttribute(buildValidationSpec).Validators
}

func buildValidationMatchTypeDefault() defaults.String {
	return policytest.MatchTypeAttribute(buildValidationSpec).Default
}

// ── harness ──────────────────────────────────────────────────────────────────

type buildValidationHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema resource.SchemaResponse
}

func newBuildValidationHarness(t *testing.T) buildValidationHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	r := policytest.NewResource(buildValidationSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	h := buildValidationHarness{r: r, mock: mock}
	r.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h buildValidationHarness) plan(t *testing.T, m buildValidationModel) tfsdk.Plan {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: st.Raw}
}

func (h buildValidationHarness) state(t *testing.T, m buildValidationModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func buildValidationTestSettings(t *testing.T, mutate func(*buildValidationSettingsModel)) types.List {
	t.Helper()
	scope, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: scopeAttrTypes()}, []scopeModel{{
		RepositoryID:  types.StringValue(buildValidationTestRepo),
		RepositoryRef: types.StringValue("refs/heads/release"),
		MatchType:     types.StringValue("Exact"),
	}})
	require.False(t, diags.HasError())
	patterns, diags := types.ListValueFrom(context.Background(), types.StringType, []string{"/WebApp/*", "*.cs"})
	require.False(t, diags.HasError())
	s := buildValidationSettingsModel{
		BuildDefinitionID:       types.Int64Value(42),
		DisplayName:             types.StringValue("build validation"),
		ManualQueueOnly:         types.BoolValue(false),
		QueueOnSourceUpdateOnly: types.BoolValue(true),
		ValidDuration:           types.Int64Value(720),
		FilenamePatterns:        patterns,
		Scope:                   scope,
	}
	if mutate != nil {
		mutate(&s)
	}
	list, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: buildValidationSettingsAttrTypes()}, []buildValidationSettingsModel{s})
	require.False(t, diags.HasError())
	return list
}

// buildValidationPlanModel is what Terraform hands Create: configured fields
// known, the server-computed ones unknown.
func buildValidationPlanModel(t *testing.T) buildValidationModel {
	t.Helper()
	return buildValidationModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(buildValidationTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
		IsEnterpriseManaged: types.BoolUnknown(),
		Settings:            buildValidationTestSettings(t, nil),
	}
}

func buildValidationAPIConfig(id, revision int, settings map[string]interface{}) *policy.PolicyConfiguration {
	typeID := BuildValidation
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

func buildValidationAPISettings(displayName string, extra map[string]interface{}) map[string]interface{} {
	s := map[string]interface{}{
		"buildDefinitionId":       float64(42),
		"displayName":             displayName,
		"manualQueueOnly":         false,
		"queueOnSourceUpdateOnly": true,
		"validDuration":           float64(720),
		"filenamePatterns":        []interface{}{"/WebApp/*", "*.cs"},
		"scope": []interface{}{map[string]interface{}{
			"repositoryId": buildValidationTestRepo, "refName": "refs/heads/release", "matchKind": "Exact",
		}},
	}
	for k, v := range extra {
		s[k] = v
	}
	return s
}

func (h buildValidationHarness) create(t *testing.T, m buildValidationModel) (*resource.CreateResponse, buildValidationModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, m)}, resp)
	var out buildValidationModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

// ── policy-029: the settings block ──────────────────────────────────────────

func TestUnitBuildValidation_SettingsBlockRequiresExactlyOne(t *testing.T) {
	h := newBuildValidationHarness(t)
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

	elem := types.ObjectType{AttrTypes: buildValidationSettingsAttrTypes()}
	assert.True(t, run(types.ListNull(elem)), "an omitted settings block is rejected at validation, not a panic in Create")
	assert.True(t, run(types.ListValueMust(elem, nil)), "an empty settings list is rejected")
	assert.False(t, run(buildValidationTestSettings(t, nil)), "one settings block is accepted")

	one := buildValidationTestSettings(t, nil)
	two := types.ListValueMust(one.ElementType(context.Background()), append(one.Elements(), one.Elements()...))
	assert.True(t, run(two), "two settings blocks are rejected")
}

func TestUnitBuildValidation_ExpandWithoutSettingsReturnsDiagnostic(t *testing.T) {
	model := buildValidationPlanModel(t)
	model.Settings = types.ListValueMust(types.ObjectType{AttrTypes: buildValidationSettingsAttrTypes()}, nil)

	assert.NotPanics(t, func() {
		cfg, _, diags := expandBuildValidation(context.Background(), &model)
		assert.True(t, diags.HasError(), "expand reports the missing settings block")
		assert.Nil(t, cfg)
	})
}

func TestUnitBuildValidation_CreateWithoutSettingsDoesNotCallTheAPI(t *testing.T) {
	h := newBuildValidationHarness(t) // a strict mock: any API call fails the test
	m := buildValidationPlanModel(t)
	m.Settings = types.ListValueMust(types.ObjectType{AttrTypes: buildValidationSettingsAttrTypes()}, nil)

	assert.NotPanics(t, func() {
		resp, _ := h.create(t, m)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

// ── policy-030: scope.match_type ─────────────────────────────────────────────

func TestUnitBuildValidation_MatchTypeValidator(t *testing.T) {
	validators := buildValidationMatchTypeValidators()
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

func TestUnitBuildValidation_MatchTypeDefaultsToExact(t *testing.T) {
	resp := &defaults.StringResponse{}
	buildValidationMatchTypeDefault().DefaultString(context.Background(), defaults.StringRequest{}, resp)
	assert.Equal(t, "Exact", resp.PlanValue.ValueString())
}

func TestUnitBuildValidation_SchemaWiresTheMatchTypeValidatorAndDefault(t *testing.T) {
	h := newBuildValidationHarness(t)
	settings := h.schema.Schema.Blocks["settings"].(schema.ListNestedBlock)
	scope := settings.NestedObject.Blocks["scope"].(schema.ListNestedBlock)
	matchType := scope.NestedObject.Attributes["match_type"].(schema.StringAttribute)
	assert.NotNil(t, matchType.Default, "match_type carries the Exact default")
	assert.NotEmpty(t, matchType.Validators, "match_type carries the OneOf validator")
}

// ── policy-024..027: new attributes, state from the write's own response ─────

func TestUnitBuildValidation_Create_StateComesFromTheWriteResponse(t *testing.T) {
	h := newBuildValidationHarness(t)
	written := buildValidationAPIConfig(406, 1, buildValidationAPISettings("build validation", nil))

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)
	// No GetPolicyConfiguration expectation: a read straight after the write can
	// serve the old object, so Create must not issue one.

	resp, got := h.create(t, buildValidationPlanModel(t))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Nil(t, sent.IsEnterpriseManaged, "an unset is_enterprise_managed is not sent")
	assert.Equal(t, "406", got.ID.ValueString())
	assert.Equal(t, int64(1), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	assert.False(t, got.IsEnterpriseManaged.ValueBool())
	assert.False(t, got.IsEnterpriseManaged.IsUnknown())

	var settings []buildValidationSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	require.Len(t, settings, 1)
	assert.Equal(t, int64(42), settings[0].BuildDefinitionID.ValueInt64())
	assert.Equal(t, "build validation", settings[0].DisplayName.ValueString())
}

func TestUnitBuildValidation_Create_SendsIsEnterpriseManaged(t *testing.T) {
	h := newBuildValidationHarness(t)
	written := buildValidationAPIConfig(407, 1, buildValidationAPISettings("build validation", nil))
	written.IsEnterpriseManaged = converter.Bool(true)

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return written, nil
		},
	)

	m := buildValidationPlanModel(t)
	m.IsEnterpriseManaged = types.BoolValue(true)
	resp, got := h.create(t, m)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

func TestUnitBuildValidation_Create_RejectsAResponseWithoutAnID(t *testing.T) {
	h := newBuildValidationHarness(t)
	written := buildValidationAPIConfig(0, 1, buildValidationAPISettings("build validation", nil))
	written.Id = nil
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(written, nil)

	assert.NotPanics(t, func() {
		resp, _ := h.create(t, buildValidationPlanModel(t))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitBuildValidation_Update_StateComesFromTheWriteResponse(t *testing.T) {
	h := newBuildValidationHarness(t)
	written := buildValidationAPIConfig(406, 2, buildValidationAPISettings("renamed", nil))

	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			assert.Equal(t, 406, *a.ConfigurationId)
			return written, nil
		},
	)
	// A GET here would return revision 1 and the old display name (the service is
	// eventually consistent after a write); the mock has no Get expectation, so
	// Update must not read.

	prior := buildValidationPlanModel(t)
	prior.ID = types.StringValue("406")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Test Creator")
	prior.CreatedDate = types.StringValue("2026-12-04T09:26:02.3743149Z")
	prior.IsEnterpriseManaged = types.BoolValue(false)

	plan := prior
	plan.ID = types.StringUnknown()
	plan.Revision = types.Int64Unknown()
	plan.Settings = buildValidationTestSettings(t, func(s *buildValidationSettingsModel) { s.DisplayName = types.StringValue("renamed") })

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, plan), State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got buildValidationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(2), got.Revision.ValueInt64(), "the new revision comes from the PUT response")
	assert.Equal(t, "renamed", sent.Settings.(map[string]interface{})["displayName"])
	var settings []buildValidationSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	assert.Equal(t, "renamed", settings[0].DisplayName.ValueString())
}

func TestUnitBuildValidation_Update_RejectsAnUnparsableID(t *testing.T) {
	h := newBuildValidationHarness(t)
	prior := buildValidationPlanModel(t)
	prior.ID = types.StringValue("not-a-number")
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Update(context.Background(), resource.UpdateRequest{Plan: h.plan(t, prior), State: h.state(t, prior)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitBuildValidation_Create_SurfacesAPIError(t *testing.T) {
	h := newBuildValidationHarness(t)
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := h.create(t, buildValidationPlanModel(t))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitBuildValidation_Read_ExposesTheEnvelope(t *testing.T) {
	h := newBuildValidationHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(
		buildValidationAPIConfig(406, 3, buildValidationAPISettings("build validation", nil)), nil,
	)

	prior := buildValidationPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got buildValidationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	assert.False(t, got.IsEnterpriseManaged.ValueBool())
}

func TestUnitBuildValidation_Read_RemovesAResourceDeletedOutsideTerraform(t *testing.T) {
	h := newBuildValidationHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)

	prior := buildValidationPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "state is removed on 404")
}

func TestUnitBuildValidation_Read_OtherErrorsAreReturned(t *testing.T) {
	h := newBuildValidationHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))

	prior := buildValidationPlanModel(t)
	prior.ID = types.StringValue("406")
	resp := &resource.ReadResponse{State: h.state(t, prior)}
	h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "a transient error does not drop the resource from state")
}

// ── policy-028: the data source ──────────────────────────────────────────────

type buildValidationDataHarness struct {
	d      datasource.DataSource
	mock   *azdosdkmocks.MockPolicyClient
	schema datasource.SchemaResponse
}

func newBuildValidationDataHarness(t *testing.T) buildValidationDataHarness {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPolicyClient(ctrl)
	d := policytest.NewDataSource(buildValidationSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	h := buildValidationDataHarness{d: d, mock: mock}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

func (h buildValidationDataHarness) read(t *testing.T, id, projectID string) (*datasource.ReadResponse, buildValidationModel) {
	t.Helper()
	cfg := tfsdk.Config{Schema: h.schema.Schema}
	st := tfsdk.State{Schema: h.schema.Schema}
	m := buildValidationModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(projectID),
		Enabled: types.BoolNull(), Blocking: types.BoolNull(), Revision: types.Int64Null(),
		CreatedBy: types.StringNull(), CreatedDate: types.StringNull(), IsEnterpriseManaged: types.BoolNull(),
		Settings: types.ListNull(types.ObjectType{AttrTypes: buildValidationSettingsAttrTypes()}),
	}
	require.False(t, st.Set(context.Background(), m).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: st.Raw}}
	h.d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	var out buildValidationModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestUnitBuildValidationDataSource_ReadsTheConfigurationWithTheResourcesAttributes(t *testing.T) {
	h := newBuildValidationDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.GetPolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			assert.Equal(t, 406, *a.ConfigurationId)
			assert.Equal(t, buildValidationTestProject, *a.Project)
			return buildValidationAPIConfig(406, 3, buildValidationAPISettings("ci gate", map[string]interface{}{"manualQueueOnly": true})), nil
		},
	)

	resp, got := h.read(t, "406", buildValidationTestProject)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "406", got.ID.ValueString())
	assert.True(t, got.Enabled.ValueBool())
	assert.True(t, got.Blocking.ValueBool())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.Equal(t, "Test Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:26:02.3743149Z", got.CreatedDate.ValueString())
	var settings []buildValidationSettingsModel
	require.False(t, got.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	require.Len(t, settings, 1)
	assert.Equal(t, int64(42), settings[0].BuildDefinitionID.ValueInt64())
	assert.Equal(t, "ci gate", settings[0].DisplayName.ValueString())
	assert.True(t, settings[0].ManualQueueOnly.ValueBool())
	assert.Equal(t, int64(720), settings[0].ValidDuration.ValueInt64())
	var patterns []string
	require.False(t, settings[0].FilenamePatterns.ElementsAs(context.Background(), &patterns, false).HasError())
	assert.Equal(t, []string{"/WebApp/*", "*.cs"}, patterns)
	var scopes []scopeModel
	require.False(t, settings[0].Scope.ElementsAs(context.Background(), &scopes, false).HasError())
	require.Len(t, scopes, 1)
	assert.Equal(t, "Exact", scopes[0].MatchType.ValueString())
}

func TestUnitBuildValidationDataSource_RejectsAConfigurationOfAnotherType(t *testing.T) {
	h := newBuildValidationDataHarness(t)
	cfg := buildValidationAPIConfig(406, 1, buildValidationAPISettings("x", nil))
	other := uuid.MustParse("fa4e907d-c16b-4a4c-9dfa-4906e5d171dd") // minimum number of reviewers
	cfg.Type = &policy.PolicyTypeRef{Id: &other}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)

	resp, _ := h.read(t, "406", buildValidationTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a build validation")
}

func TestUnitBuildValidationDataSource_NotFoundIsAnError(t *testing.T) {
	h := newBuildValidationDataHarness(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)
	resp, _ := h.read(t, "406", buildValidationTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestUnitBuildValidationDataSource_SoftDeletedIsNotFound(t *testing.T) {
	h := newBuildValidationDataHarness(t)
	cfg := buildValidationAPIConfig(406, 1, buildValidationAPISettings("x", nil))
	cfg.IsDeleted = converter.Bool(true)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)
	resp, _ := h.read(t, "406", buildValidationTestProject)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitBuildValidationDataSource_OtherErrorsAreReturnedAndBadIDsRejected(t *testing.T) {
	h := newBuildValidationDataHarness(t)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
	resp, _ := h.read(t, "406", buildValidationTestProject)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")

	resp, _ = h.read(t, "abc", buildValidationTestProject) // no API call expected
	require.True(t, resp.Diagnostics.HasError())
}
