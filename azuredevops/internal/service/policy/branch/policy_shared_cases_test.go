//go:build all

package branch

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase/policytest"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// The cases every settings-block branch policy shares, because they are
// behaviour of policybase and not of any one policy type. A type's own file
// keeps what depends on its settings: expand, flatten and the settings
// attributes of its write responses.

const (
	sharedTestProject = "6ddb680c-093d-4953-9561-2266eb7af800"
	sharedTestRepo    = "11111111-2222-3333-4444-555555555555"
	sharedCreatedBy   = "Test Creator"
	sharedCreatedDate = "2026-12-04T09:26:02.3743149Z"
)

// sharedPolicy describes one settings-block branch policy type to the shared cases.
type sharedPolicy struct {
	name      string
	spec      policybase.Spec
	planModel func(t *testing.T) any
	apiConfig func(id, revision int) *policy.PolicyConfiguration
	// dataConfig is the configuration the data source read serves; apiConfig when nil.
	dataConfig func(id, revision int) *policy.PolicyConfiguration
	// dataSettings are the settings attributes the data source read must flatten
	// out of dataConfig: bool, int64, string or []string values.
	dataSettings map[string]any
}

func sharedPolicies() []sharedPolicy {
	return []sharedPolicy{
		{
			name: "CommentResolution", spec: commentResolutionSpec,
			planModel: func(t *testing.T) any { return commentResolutionPlanModel(t) },
			apiConfig: commentResolutionAPIConfig,
		},
		{
			name: "WorkItemLinking", spec: workItemLinkingSpec,
			planModel: func(t *testing.T) any { return workItemLinkingPlanModel(t) },
			apiConfig: workItemLinkingAPIConfig,
		},
		{
			name: "AutoReviewers", spec: autoReviewersSpec,
			planModel: func(t *testing.T) any { return autoReviewersPlanModel(t) },
			apiConfig: func(id, rev int) *policy.PolicyConfiguration {
				return autoReviewersAPIConfig(id, rev, autoReviewersAPISettings(1, nil))
			},
			dataConfig: func(id, rev int) *policy.PolicyConfiguration {
				return autoReviewersAPIConfig(id, rev, autoReviewersAPISettings(4, map[string]interface{}{"creatorVoteCounts": true}))
			},
			dataSettings: map[string]any{
				"minimum_number_of_reviewers": int64(4),
				"submitter_can_vote":          true,
				"message":                     "auto",
				"auto_reviewer_ids":           []string{autoReviewersTestReviewer},
				"path_filters":                []string{"*/API*.cs"},
			},
		},
		{
			name: "BuildValidation", spec: buildValidationSpec,
			planModel: func(t *testing.T) any { return buildValidationPlanModel(t) },
			apiConfig: func(id, rev int) *policy.PolicyConfiguration {
				return buildValidationAPIConfig(id, rev, buildValidationAPISettings("build validation", nil))
			},
			dataConfig: func(id, rev int) *policy.PolicyConfiguration {
				return buildValidationAPIConfig(id, rev, buildValidationAPISettings("ci gate", map[string]interface{}{"manualQueueOnly": true}))
			},
			dataSettings: map[string]any{
				"build_definition_id": int64(42),
				"display_name":        "ci gate",
				"manual_queue_only":   true,
				"valid_duration":      int64(720),
				"filename_patterns":   []string{"/WebApp/*", "*.cs"},
			},
		},
		{
			name: "MergeTypes", spec: mergeTypesSpec,
			planModel: func(t *testing.T) any { return mergeTypesPlanModel(t) },
			apiConfig: func(id, rev int) *policy.PolicyConfiguration {
				return mergeTypesAPIConfig(id, rev, mergeTypesAPISettings(nil))
			},
			dataConfig: func(id, rev int) *policy.PolicyConfiguration {
				return mergeTypesAPIConfig(id, rev, mergeTypesAPISettings(map[string]interface{}{"allowNoFastForward": true}))
			},
			dataSettings: map[string]any{
				"allow_squash":                true,
				"allow_basic_no_fast_forward": true,
			},
		},
		{
			name: "MinReviewers", spec: minReviewersSpec,
			planModel: func(t *testing.T) any { return minReviewersPlanModel(t) },
			apiConfig: func(id, rev int) *policy.PolicyConfiguration {
				return minReviewersAPIConfig(id, rev, minReviewersAPISettings(2, nil))
			},
			dataConfig: func(id, rev int) *policy.PolicyConfiguration {
				return minReviewersAPIConfig(id, rev, minReviewersAPISettings(4, map[string]interface{}{"creatorVoteCounts": true}))
			},
			dataSettings: map[string]any{
				"reviewer_count":     int64(4),
				"submitter_can_vote": true,
			},
		},
	}
}

// forEachSharedPolicy runs one subtest per policy type.
func forEachSharedPolicy(t *testing.T, fn func(t *testing.T, p sharedPolicy)) {
	t.Helper()
	for _, p := range sharedPolicies() {
		t.Run(p.name, func(t *testing.T) { fn(t, p) })
	}
}

// ── harness over untyped state, so one body serves every policy type ─────────

type sharedHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema resource.SchemaResponse
}

func newSharedHarness(t *testing.T, p sharedPolicy) sharedHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	r := policytest.NewResource(p.spec, &client.AggregatedClient{PolicyClient: mock})
	h := sharedHarness{r: r, mock: mock}
	r.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

// state is model as a state, with overrides applied to top-level attributes.
func (h sharedHarness) state(t *testing.T, model any, overrides map[string]attr.Value) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), model).HasError())
	for name, v := range overrides {
		require.False(t, st.SetAttribute(context.Background(), path.Root(name), v).HasError(), name)
	}
	return st
}

func (h sharedHarness) plan(t *testing.T, model any, overrides map[string]attr.Value) tfsdk.Plan {
	t.Helper()
	return tfsdk.Plan{Schema: h.schema.Schema, Raw: h.state(t, model, overrides).Raw}
}

func (h sharedHarness) create(t *testing.T, model any, overrides map[string]attr.Value) *resource.CreateResponse {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: h.plan(t, model, overrides)}, resp)
	return resp
}

// priorOverrides turn a plan model into the state of an applied resource.
func priorOverrides(id string, revision int64, enterpriseManaged bool) map[string]attr.Value {
	return map[string]attr.Value{
		"id":                    types.StringValue(id),
		"revision":              types.Int64Value(revision),
		"created_by":            types.StringValue(sharedCreatedBy),
		"created_date":          types.StringValue(sharedCreatedDate),
		"is_enterprise_managed": types.BoolValue(enterpriseManaged),
	}
}

// attrValue reads one attribute of a state at p as T.
func attrValue[T attr.Value](t *testing.T, st tfsdk.State, p path.Path) T {
	t.Helper()
	var v T
	require.False(t, st.GetAttribute(context.Background(), p, &v).HasError(), p.String())
	return v
}

// emptySettings is a settings list with no block, of the type the schema declares.
func (h sharedHarness) emptySettings() types.List {
	block := h.schema.Schema.Blocks["settings"].(schema.ListNestedBlock)
	return types.ListValueMust(block.NestedObject.Type(), nil)
}

func settingsOverride(l types.List) map[string]attr.Value {
	return map[string]attr.Value{"settings": l}
}

// ── the settings block ───────────────────────────────────────────────────────

func TestUnitBranchPolicy_SettingsBlockRequiresExactlyOne(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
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

		one := attrValue[types.List](t, h.state(t, p.planModel(t), nil), path.Root("settings"))
		assert.True(t, run(types.ListNull(one.ElementType(context.Background()))), "an omitted settings block is rejected at validation, not a panic in Create")
		assert.True(t, run(h.emptySettings()), "an empty settings list is rejected")
		assert.False(t, run(one), "one settings block is accepted")

		two := types.ListValueMust(one.ElementType(context.Background()), append(one.Elements(), one.Elements()...))
		assert.True(t, run(two), "two settings blocks are rejected")
	})
}

func TestUnitBranchPolicy_ExpandWithoutSettingsReturnsDiagnostic(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		var obj types.Object
		st := h.state(t, p.planModel(t), settingsOverride(h.emptySettings()))
		require.False(t, st.Get(context.Background(), &obj).HasError())

		assert.NotPanics(t, func() {
			cfg, _, diags := policytest.Expand(context.Background(), p.spec, obj)
			assert.True(t, diags.HasError(), "expand reports the missing settings block")
			assert.Nil(t, cfg)
		})
	})
}

func TestUnitBranchPolicy_CreateWithoutSettingsDoesNotCallTheAPI(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p) // a strict mock: any API call fails the test

		assert.NotPanics(t, func() {
			resp := h.create(t, p.planModel(t), settingsOverride(h.emptySettings()))
			assert.True(t, resp.Diagnostics.HasError())
		})
	})
}

// ── scope.match_type ─────────────────────────────────────────────────────────

func TestUnitBranchPolicy_MatchTypeValidator(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		validators := policytest.MatchTypeAttribute(p.spec).Validators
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
	})
}

func TestUnitBranchPolicy_MatchTypeDefaultsToExact(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		resp := &defaults.StringResponse{}
		policytest.MatchTypeAttribute(p.spec).Default.DefaultString(context.Background(), defaults.StringRequest{}, resp)
		assert.Equal(t, "Exact", resp.PlanValue.ValueString())
	})
}

func TestUnitBranchPolicy_SchemaWiresTheMatchTypeValidatorAndDefault(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		scope := h.schema.Schema.Blocks["settings"].(schema.ListNestedBlock).NestedObject.Blocks["scope"].(schema.ListNestedBlock)
		matchType, ok := scope.NestedObject.Attributes["match_type"].(schema.StringAttribute)
		require.True(t, ok)
		assert.NotEmpty(t, matchType.Validators, "match_type carries the OneOf validator")
		assert.NotNil(t, matchType.Default, "match_type defaults to Exact")
	})
}

// ── Create and Update: state comes from the write's own response ─────────────

func TestUnitBranchPolicy_Create_StateComesFromTheWriteResponse(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		written := p.apiConfig(406, 1)

		var sent *policy.PolicyConfiguration
		h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
				sent = a.Configuration
				return written, nil
			},
		)
		// No GetPolicyConfiguration expectation: a read straight after the write can
		// serve the old object, so Create must not issue one.

		resp := h.create(t, p.planModel(t), nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		assert.Nil(t, sent.IsEnterpriseManaged, "an unset is_enterprise_managed is not sent")
		assert.Equal(t, "406", attrValue[types.String](t, resp.State, path.Root("id")).ValueString())
		assert.Equal(t, int64(1), attrValue[types.Int64](t, resp.State, path.Root("revision")).ValueInt64())
		assert.Equal(t, sharedCreatedBy, attrValue[types.String](t, resp.State, path.Root("created_by")).ValueString())
		assert.Equal(t, sharedCreatedDate, attrValue[types.String](t, resp.State, path.Root("created_date")).ValueString())
		managed := attrValue[types.Bool](t, resp.State, path.Root("is_enterprise_managed"))
		assert.False(t, managed.ValueBool())
		assert.False(t, managed.IsUnknown())
	})
}

func TestUnitBranchPolicy_Create_SendsIsEnterpriseManaged(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		written := p.apiConfig(407, 1)
		written.IsEnterpriseManaged = converter.Bool(true)

		var sent *policy.PolicyConfiguration
		h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
				sent = a.Configuration
				return written, nil
			},
		)

		resp := h.create(t, p.planModel(t), map[string]attr.Value{"is_enterprise_managed": types.BoolValue(true)})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		require.NotNil(t, sent.IsEnterpriseManaged)
		assert.True(t, *sent.IsEnterpriseManaged)
		assert.True(t, attrValue[types.Bool](t, resp.State, path.Root("is_enterprise_managed")).ValueBool())
	})
}

func TestUnitBranchPolicy_Update_StateComesFromTheWriteResponse(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		written := p.apiConfig(406, 2)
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

		prior := priorOverrides("406", 1, false)
		planOverrides := priorOverrides("406", 1, false)
		planOverrides["id"] = types.StringUnknown()
		planOverrides["revision"] = types.Int64Unknown()
		planOverrides["enabled"] = types.BoolValue(false)

		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
		h.r.Update(context.Background(), resource.UpdateRequest{
			Plan:  h.plan(t, p.planModel(t), planOverrides),
			State: h.state(t, p.planModel(t), prior),
		}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		assert.Equal(t, int64(2), attrValue[types.Int64](t, resp.State, path.Root("revision")).ValueInt64(), "the new revision comes from the PUT response")
		assert.False(t, attrValue[types.Bool](t, resp.State, path.Root("enabled")).ValueBool())
		assert.Equal(t, "406", attrValue[types.String](t, resp.State, path.Root("id")).ValueString())
	})
}

func TestUnitBranchPolicy_Update_SendsAChangedIsEnterpriseManaged(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		written := p.apiConfig(408, 2)
		written.IsEnterpriseManaged = converter.Bool(false)

		var sent *policy.PolicyConfiguration
		h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
				sent = a.Configuration
				return written, nil
			},
		)

		prior := priorOverrides("408", 1, true)
		planOverrides := priorOverrides("408", 1, true)
		planOverrides["id"] = types.StringUnknown()
		planOverrides["revision"] = types.Int64Unknown()
		planOverrides["is_enterprise_managed"] = types.BoolValue(false)

		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
		h.r.Update(context.Background(), resource.UpdateRequest{
			Plan:  h.plan(t, p.planModel(t), planOverrides),
			State: h.state(t, p.planModel(t), prior),
		}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		require.NotNil(t, sent.IsEnterpriseManaged, "a changed is_enterprise_managed is sent")
		assert.False(t, *sent.IsEnterpriseManaged)
		assert.False(t, attrValue[types.Bool](t, resp.State, path.Root("is_enterprise_managed")).ValueBool())
		assert.Equal(t, int64(2), attrValue[types.Int64](t, resp.State, path.Root("revision")).ValueInt64())
	})
}

func TestUnitBranchPolicy_Update_RejectsAnUnparsableID(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p) // strict mock: no API call may happen
		overrides := map[string]attr.Value{"id": types.StringValue("not-a-number")}
		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: h.schema.Schema}}
		h.r.Update(context.Background(), resource.UpdateRequest{
			Plan:  h.plan(t, p.planModel(t), overrides),
			State: h.state(t, p.planModel(t), overrides),
		}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitBranchPolicy_Create_SurfacesAPIError(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := h.create(t, p.planModel(t), nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})
}

// ── Read ─────────────────────────────────────────────────────────────────────

func TestUnitBranchPolicy_Read_RemovesAResourceDeletedOutsideTerraform(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)

		overrides := map[string]attr.Value{"id": types.StringValue("406")}
		resp := &resource.ReadResponse{State: h.state(t, p.planModel(t), overrides)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, p.planModel(t), overrides)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "state is removed on 404")
	})
}

func TestUnitBranchPolicy_Read_OtherErrorsAreReturned(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))

		overrides := map[string]attr.Value{"id": types.StringValue("406")}
		resp := &resource.ReadResponse{State: h.state(t, p.planModel(t), overrides)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, p.planModel(t), overrides)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull(), "a transient error does not drop the resource from state")
	})
}

// ── the data source ──────────────────────────────────────────────────────────

type sharedDataHarness struct {
	d      datasource.DataSource
	mock   *azdosdkmocks.MockPolicyClient
	schema datasource.SchemaResponse
}

func newSharedDataHarness(t *testing.T, p sharedPolicy) sharedDataHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	d := policytest.NewDataSource(p.spec, &client.AggregatedClient{PolicyClient: mock})
	h := sharedDataHarness{d: d, mock: mock}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

// read runs the data source with only id and project_id configured.
func (h sharedDataHarness) read(t *testing.T, id, projectID string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	st := tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, st.SetAttribute(ctx, path.Root("id"), types.StringValue(id)).HasError())
	require.False(t, st.SetAttribute(ctx, path.Root("project_id"), types.StringValue(projectID)).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema.Schema, Raw: st.Raw}}
	h.d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: h.schema.Schema, Raw: st.Raw}}, resp)
	return resp
}

func TestUnitBranchPolicyDataSource_ReadsTheConfigurationWithTheResourcesAttributes(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedDataHarness(t, p)
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a policy.GetPolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
				assert.Equal(t, 406, *a.ConfigurationId)
				assert.Equal(t, sharedTestProject, *a.Project)
				return p.dataConfigOrDefault()(406, 3), nil
			},
		)

		resp := h.read(t, "406", sharedTestProject)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		assert.Equal(t, "406", attrValue[types.String](t, resp.State, path.Root("id")).ValueString())
		assert.True(t, attrValue[types.Bool](t, resp.State, path.Root("enabled")).ValueBool())
		assert.True(t, attrValue[types.Bool](t, resp.State, path.Root("blocking")).ValueBool())
		assert.Equal(t, int64(3), attrValue[types.Int64](t, resp.State, path.Root("revision")).ValueInt64())
		assert.Equal(t, sharedCreatedBy, attrValue[types.String](t, resp.State, path.Root("created_by")).ValueString())
		assert.Equal(t, sharedCreatedDate, attrValue[types.String](t, resp.State, path.Root("created_date")).ValueString())

		scope := path.Root("settings").AtListIndex(0).AtName("scope").AtListIndex(0)
		assert.Equal(t, sharedTestRepo, attrValue[types.String](t, resp.State, scope.AtName("repository_id")).ValueString())
		assert.Equal(t, "refs/heads/release", attrValue[types.String](t, resp.State, scope.AtName("repository_ref")).ValueString())
		assert.Equal(t, "Exact", attrValue[types.String](t, resp.State, scope.AtName("match_type")).ValueString())

		settings := path.Root("settings").AtListIndex(0)
		for name, want := range p.dataSettings {
			assertSettingsAttribute(t, resp.State, settings.AtName(name), want)
		}
	})
}

func (p sharedPolicy) dataConfigOrDefault() func(id, revision int) *policy.PolicyConfiguration {
	if p.dataConfig != nil {
		return p.dataConfig
	}
	return p.apiConfig
}

// assertSettingsAttribute checks one attribute of a state against a bool, int64,
// string or []string.
func assertSettingsAttribute(t *testing.T, st tfsdk.State, at path.Path, want any) {
	t.Helper()
	switch w := want.(type) {
	case bool:
		assert.Equal(t, w, attrValue[types.Bool](t, st, at).ValueBool(), at.String())
	case int64:
		assert.Equal(t, w, attrValue[types.Int64](t, st, at).ValueInt64(), at.String())
	case string:
		assert.Equal(t, w, attrValue[types.String](t, st, at).ValueString(), at.String())
	case []string:
		var got []string
		require.False(t, attrValue[types.List](t, st, at).ElementsAs(context.Background(), &got, false).HasError(), at.String())
		assert.Equal(t, w, got, at.String())
	default:
		t.Fatalf("%s: unsupported expected type %T", at, want)
	}
}

func TestUnitBranchPolicyDataSource_RejectsAConfigurationOfAnotherType(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedDataHarness(t, p)
		cfg := p.apiConfig(406, 1)
		other := uuid.MustParse("00000000-0000-4000-8000-000000000001") // a type no spec uses
		cfg.Type = &policy.PolicyTypeRef{Id: &other}
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)

		resp := h.read(t, "406", sharedTestProject)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a "+p.spec.Noun)
	})
}

func TestUnitBranchPolicyDataSource_NotFoundIsAnError(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedDataHarness(t, p)
		notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, notFound)
		resp := h.read(t, "406", sharedTestProject)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
}

func TestUnitBranchPolicyDataSource_SoftDeletedIsNotFound(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedDataHarness(t, p)
		cfg := p.apiConfig(406, 1)
		cfg.IsDeleted = converter.Bool(true)
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(cfg, nil)
		resp := h.read(t, "406", sharedTestProject)
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitBranchPolicyDataSource_OtherErrorsAreReturnedAndBadIDsRejected(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedDataHarness(t, p)
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := h.read(t, "406", sharedTestProject)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")

		resp = h.read(t, "abc", sharedTestProject) // no API call expected
		require.True(t, resp.Diagnostics.HasError())
	})
}
