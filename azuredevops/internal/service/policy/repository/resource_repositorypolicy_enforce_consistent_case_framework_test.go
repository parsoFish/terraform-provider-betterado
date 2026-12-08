//go:build all || resource_repositorypolicy_enforce_consistent_case

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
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

type enforceConsistentCaseModel struct {
	ID                    types.String `tfsdk:"id"`
	ProjectID             types.String `tfsdk:"project_id"`
	Enabled               types.Bool   `tfsdk:"enabled"`
	Blocking              types.Bool   `tfsdk:"blocking"`
	RepositoryIDs         types.List   `tfsdk:"repository_ids"`
	EnforceConsistentCase types.Bool   `tfsdk:"enforce_consistent_case"`

	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`

	// The other settings of the Git repository settings policy type; null is unset.
	AllowedForkTargets                   types.Int64 `tfsdk:"allowed_fork_targets"`
	BreadcrumbDays                       types.Int64 `tfsdk:"breadcrumb_days"`
	CopilotReviewEffortLevel             types.Int64 `tfsdk:"copilot_review_effort_level"`
	CopilotReviewerEnabled               types.Bool  `tfsdk:"copilot_reviewer_enabled"`
	DetectRenameFalsePositivesByDefault  types.Bool  `tfsdk:"detect_rename_false_positives_by_default"`
	GvfsAllowedVersionRanges             types.List  `tfsdk:"gvfs_allowed_version_ranges"`
	GvfsExemptUsers                      types.List  `tfsdk:"gvfs_exempt_users"`
	GvfsOnly                             types.Bool  `tfsdk:"gvfs_only"`
	InheritPullRequestCreationMode       types.Bool  `tfsdk:"inherit_pull_request_creation_mode"`
	OptimizedByDefault                   types.Bool  `tfsdk:"optimized_by_default"`
	RejectDotGit                         types.Bool  `tfsdk:"reject_dot_git"`
	RepoPullRequestAsDraftByDefault      types.Bool  `tfsdk:"repo_pull_request_as_draft_by_default"`
	RepoPullRequestAutoCompleteByDefault types.Bool  `tfsdk:"repo_pull_request_auto_complete_by_default"`
	RevertEnabled                        types.Bool  `tfsdk:"revert_enabled"`
	StrictVoteMode                       types.Bool  `tfsdk:"strict_vote_mode"`
}

func expandEnforceConsistentCase(ctx context.Context, m *enforceConsistentCaseModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, enforceConsistentCaseSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenEnforceConsistentCase(ctx context.Context, m *enforceConsistentCaseModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, enforceConsistentCaseSpec, m, pc, *projectID)
}

const enforceCaseTestProject = "11111111-1111-1111-1111-111111111111"

func enforceCaseTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewEnforceConsistentCaseResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

// enforceCaseTestNullSettings sets every extra setting of the model to a typed null.
func enforceCaseTestNullSettings(m enforceConsistentCaseModel) enforceConsistentCaseModel {
	m.GvfsAllowedVersionRanges = types.ListNull(caseEnforceVersionRangeType)
	m.GvfsExemptUsers = types.ListNull(types.StringType)
	return m
}

func enforceCaseTestModel(enforce bool) enforceConsistentCaseModel {
	return enforceCaseTestNullSettings(enforceConsistentCaseModel{
		ID:                    types.StringUnknown(),
		ProjectID:             types.StringValue(enforceCaseTestProject),
		Enabled:               types.BoolValue(true),
		Blocking:              types.BoolValue(true),
		RepositoryIDs:         types.ListValueMust(types.StringType, nil),
		EnforceConsistentCase: types.BoolValue(enforce),
		IsEnterpriseManaged:   types.BoolValue(true),
		Revision:              types.Int64Unknown(),
		CreatedBy:             types.StringUnknown(),
		CreatedDate:           types.StringUnknown(),
	})
}

// enforceCaseTestAPI is the configuration the service returns after a write.
func enforceCaseTestAPI(id, revision int, enforce bool) *policy.PolicyConfiguration {
	typeID := CaseEnforcement
	name := "Ada Lovelace"
	return &policy.PolicyConfiguration{
		Id:                  &id,
		Revision:            &revision,
		Type:                &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:           boolPtr(true),
		IsBlocking:          boolPtr(true),
		IsEnterpriseManaged: boolPtr(true),
		CreatedBy:           &webapi.IdentityRef{DisplayName: &name},
		CreatedDate:         &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		Settings: map[string]interface{}{
			"enforceConsistentCase": enforce,
			"scope":                 []interface{}{map[string]interface{}{"repositoryId": "22222222-2222-2222-2222-222222222222"}},
		},
	}
}

type enforceCaseTestHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema schema.Schema
}

func newEnforceCaseTestHarness(t *testing.T) enforceCaseTestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	return enforceCaseTestHarness{
		r:      policytest.NewResource(enforceConsistentCaseSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()}),
		mock:   mock,
		schema: enforceCaseTestSchema(t),
	}
}

func (h enforceCaseTestHarness) state(t *testing.T, m enforceConsistentCaseModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func TestUnitEnforceConsistentCase_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newEnforceCaseTestHarness(t)
	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return enforceCaseTestAPI(41, 1, true), nil
		},
	)
	// A read straight after the write can serve the previous revision, so Create must not issue one.
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	plan := h.state(t, enforceCaseTestModel(true))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, true, sent.Settings.(map[string]interface{})["enforceConsistentCase"])
	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)

	var got enforceConsistentCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.EqualValues(t, 1, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
	assert.True(t, got.EnforceConsistentCase.ValueBool())
}

func TestUnitEnforceConsistentCase_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newEnforceCaseTestHarness(t)
	written := enforceCaseTestAPI(41, 2, false)
	// The service stamps createdDate with the time of the write, not of creation.
	written.CreatedDate = &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 45, 0, 0, time.UTC)}
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(written, nil)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	prior := enforceCaseTestModel(true)
	prior.ID = types.StringValue("41")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Ada Lovelace")
	prior.CreatedDate = types.StringValue("2026-12-04T09:30:00Z")
	next := prior
	next.EnforceConsistentCase = types.BoolValue(false)
	next.Revision = types.Int64Unknown()
	next.CreatedDate = types.StringUnknown()

	plan := h.state(t, next)
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.schema, Raw: plan.Raw},
		State: h.state(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got enforceConsistentCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Revision.ValueInt64(), "revision comes from the write response")
	assert.Equal(t, "2026-12-04T09:45:00Z", got.CreatedDate.ValueString(), "created_date follows the write response")
	assert.False(t, got.EnforceConsistentCase.ValueBool())
}

func TestUnitEnforceConsistentCase_Read_NotFoundRemovesAndOtherErrorsSurface(t *testing.T) {
	prior := enforceCaseTestModel(true)
	prior.ID = types.StringValue("41")
	t.Run("404 removes the resource", func(t *testing.T) {
		h := newEnforceCaseTestHarness(t)
		code := 404
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("a 500 is a diagnostic and keeps the state", func(t *testing.T) {
		h := newEnforceCaseTestHarness(t)
		code := 500
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestUnitEnforceConsistentCase_Expand_SendsEnterpriseFlagOnlyWhenSet(t *testing.T) {
	m := enforceCaseTestModel(true)
	m.IsEnterpriseManaged = types.BoolUnknown()
	pc, _, diags := expandEnforceConsistentCase(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Nil(t, pc.IsEnterpriseManaged, "an unset flag keeps the service's value")
	assert.Nil(t, pc.Id, "an unknown id is not sent")

	m.IsEnterpriseManaged = types.BoolNull()
	pc, _, diags = expandEnforceConsistentCase(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Nil(t, pc.IsEnterpriseManaged)

	m.IsEnterpriseManaged = types.BoolValue(false)
	pc, _, diags = expandEnforceConsistentCase(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, pc.IsEnterpriseManaged)
	assert.False(t, *pc.IsEnterpriseManaged)
}

// policy-106: the settings the resource writes are exactly the two the service holds
// for this policy type, so nothing beyond enforceConsistentCase and scope is invented.
func TestUnitEnforceConsistentCase_Expand_WritesOnlyTheServicesSettings(t *testing.T) {
	m := enforceCaseTestModel(false)
	pc, _, diags := expandEnforceConsistentCase(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	settings, ok := pc.Settings.(map[string]interface{})
	require.True(t, ok)
	assert.Len(t, settings, 2)
	assert.Equal(t, false, settings["enforceConsistentCase"])
	assert.Contains(t, settings, "scope")
	require.NotNil(t, pc.Type)
	assert.Equal(t, CaseEnforcement, *pc.Type.Id)
}

func TestUnitEnforceConsistentCase_Flatten_ReportsMalformedConfigurations(t *testing.T) {
	project := enforceCaseTestProject
	var m enforceConsistentCaseModel
	pc := enforceCaseTestAPI(41, 3, true)
	pc.Revision, pc.CreatedBy, pc.CreatedDate, pc.IsEnterpriseManaged = nil, nil, nil, nil
	require.False(t, flattenEnforceConsistentCase(context.Background(), &m, pc, &project).HasError())
	assert.True(t, m.Revision.IsNull(), "an absent revision is null, not zero")
	assert.Equal(t, "", m.CreatedBy.ValueString())
	assert.Equal(t, "", m.CreatedDate.ValueString())
	assert.False(t, m.IsEnterpriseManaged.ValueBool())

	noID := enforceCaseTestAPI(41, 1, true)
	noID.Id = nil
	assert.True(t, flattenEnforceConsistentCase(context.Background(), &m, noID, &project).HasError())
	assert.True(t, flattenEnforceConsistentCase(context.Background(), &m, nil, &project).HasError())
}

func TestUnitEnforceConsistentCase_Schema_NewAttributes(t *testing.T) {
	attrs := enforceCaseTestSchema(t).Attributes
	for _, name := range []string{"revision", "created_by", "created_date"} {
		a := attrs[name]
		require.NotNil(t, a, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
	}
	a := attrs["is_enterprise_managed"]
	require.NotNil(t, a)
	assert.True(t, a.IsOptional() && a.IsComputed())
}

// ── the data source ──────────────────────────────────────────────────────────

func enforceCaseTestDataSource(t *testing.T) (datasource.DataSource, *azdosdkmocks.MockPolicyClient, datasource.SchemaResponse) {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	ds := policytest.NewDataSource(enforceConsistentCaseSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	var sresp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	return ds, mock, sresp
}

func enforceCaseTestDataRead(t *testing.T, ds datasource.DataSource, sresp datasource.SchemaResponse, id string) *datasource.ReadResponse {
	t.Helper()
	cfg := tfsdk.Config{Schema: sresp.Schema}
	st := tfsdk.State{Schema: sresp.Schema}
	in := enforceCaseTestNullSettings(enforceConsistentCaseModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(enforceCaseTestProject),
		RepositoryIDs: types.ListNull(types.StringType),
	})
	require.False(t, st.Set(context.Background(), &in).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func TestUnitEnforceConsistentCaseDataSource_DecodesTheSameAttributesAsTheResource(t *testing.T) {
	ds, mock, sresp := enforceCaseTestDataSource(t)
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(enforceCaseTestAPI(41, 5, true), nil)
	resp := enforceCaseTestDataRead(t, ds, sresp, "41")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got enforceConsistentCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.True(t, got.EnforceConsistentCase.ValueBool())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
	assert.EqualValues(t, 5, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	var repos []string
	require.False(t, got.RepositoryIDs.ElementsAs(context.Background(), &repos, false).HasError())
	assert.Equal(t, []string{"22222222-2222-2222-2222-222222222222"}, repos)
}

func TestUnitEnforceConsistentCaseDataSource_RefusesBadInput(t *testing.T) {
	other := enforceCaseTestAPI(41, 1, true)
	otherType := PathLength
	other.Type = &policy.PolicyTypeRef{Id: &otherType}
	untyped := enforceCaseTestAPI(41, 1, true)
	untyped.Type = nil
	deleted := enforceCaseTestAPI(41, 1, true)
	deleted.IsDeleted = boolPtr(true)

	for name, pc := range map[string]*policy.PolicyConfiguration{
		"another policy type": other, "no type": untyped, "deleted": deleted, "nil": nil,
	} {
		t.Run(name, func(t *testing.T) {
			ds, mock, sresp := enforceCaseTestDataSource(t)
			mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, nil)
			assert.True(t, enforceCaseTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
		})
	}
	t.Run("not found", func(t *testing.T) {
		ds, mock, sresp := enforceCaseTestDataSource(t)
		code := 404
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := enforceCaseTestDataRead(t, ds, sresp, "41")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("server error", func(t *testing.T) {
		ds, mock, sresp := enforceCaseTestDataSource(t)
		code := 500
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		assert.True(t, enforceCaseTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
	})
	t.Run("id is not an integer", func(t *testing.T) {
		ds, _, sresp := enforceCaseTestDataSource(t)
		assert.True(t, enforceCaseTestDataRead(t, ds, sresp, "abc").Diagnostics.HasError())
	})
}
