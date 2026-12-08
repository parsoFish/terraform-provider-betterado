//go:build all || branchpolicy_scope_only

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
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase/policytest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const scopeOnlyTestProject = "11111111-1111-1111-1111-111111111111"

// scopeOnlyBranchPolicyKind names one scope-only policy type under test.
type scopeOnlyBranchPolicyKind struct {
	resourceSuffix string
	typeID         uuid.UUID
	label          string
	spec           policybase.Spec
}

var (
	copilotCodeReviewKind = scopeOnlyBranchPolicyKind{"_branch_policy_copilot_code_review", CopilotCodeReview, "Automatic Copilot code review", copilotCodeReviewSpec}
	proofOfPresenceKind   = scopeOnlyBranchPolicyKind{"_branch_policy_proof_of_presence", ProofOfPresence, "Proof Of Presence", proofOfPresenceSpec}
)

// scopeOnlyBranchPolicyModel is the state model of a scope-only branch policy
// as the tests write it.
type scopeOnlyBranchPolicyModel struct {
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

type scopeOnlyBranchPolicySettingsModel struct {
	Scope types.List `tfsdk:"scope"`
}

func scopeOnlyBranchPolicySettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"scope": types.ListType{ElemType: types.ObjectType{AttrTypes: scopeAttrTypes()}},
	}
}

func expandScopeOnlyBranchPolicy(ctx context.Context, kind scopeOnlyBranchPolicyKind, m *scopeOnlyBranchPolicyModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, kind.spec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenScopeOnlyBranchPolicy(ctx context.Context, kind scopeOnlyBranchPolicyKind, m *scopeOnlyBranchPolicyModel, pc *policy.PolicyConfiguration, projectID string) diag.Diagnostics {
	return policytest.Flatten(ctx, kind.spec, m, pc, projectID)
}

// scopeOnlyTestKinds are the policy types built on scopeOnlyBranchPolicyKind;
// every test runs against each of them.
var scopeOnlyTestKinds = map[string]scopeOnlyBranchPolicyKind{
	"copilot code review": copilotCodeReviewKind,
	"proof of presence":   proofOfPresenceKind,
}

func scopeOnlyTestSchema(t *testing.T, kind scopeOnlyBranchPolicyKind) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	policybase.NewResource(kind.spec).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

func scopeOnlyTestScope(t *testing.T, repoID, ref, match string) types.List {
	t.Helper()
	return types.ListValueMust(types.ObjectType{AttrTypes: scopeAttrTypes()}, []attr.Value{
		types.ObjectValueMust(scopeAttrTypes(), map[string]attr.Value{
			"repository_id":  types.StringValue(repoID),
			"repository_ref": types.StringValue(ref),
			"match_type":     types.StringValue(match),
		}),
	})
}

func scopeOnlyTestSettings(t *testing.T, scope types.List) types.List {
	t.Helper()
	return types.ListValueMust(types.ObjectType{AttrTypes: scopeOnlyBranchPolicySettingsAttrTypes()}, []attr.Value{
		types.ObjectValueMust(scopeOnlyBranchPolicySettingsAttrTypes(), map[string]attr.Value{"scope": scope}),
	})
}

func scopeOnlyTestModel(t *testing.T, ref string) scopeOnlyBranchPolicyModel {
	t.Helper()
	return scopeOnlyBranchPolicyModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(scopeOnlyTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(false),
		Settings:            scopeOnlyTestSettings(t, scopeOnlyTestScope(t, "", ref, "Exact")),
		IsEnterpriseManaged: types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
	}
}

func scopeOnlyTestStringPtr(s string) *string { return &s }

// scopeOnlyTestAPI is the configuration the service returns after a write.
func scopeOnlyTestAPI(kind scopeOnlyBranchPolicyKind, id, revision int, ref string) *policy.PolicyConfiguration {
	typeID := kind.typeID
	return &policy.PolicyConfiguration{
		Id:                  &id,
		Revision:            &revision,
		Type:                &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:           boolPtr(true),
		IsBlocking:          boolPtr(false),
		IsEnterpriseManaged: boolPtr(true),
		CreatedBy:           &webapi.IdentityRef{DisplayName: scopeOnlyTestStringPtr("Ada Lovelace")},
		CreatedDate:         &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		Settings: map[string]interface{}{
			"scope": []interface{}{map[string]interface{}{
				"repositoryId": nil, "refName": ref, "matchKind": "Exact",
			}},
		},
	}
}

type scopeOnlyTestHarness struct {
	kind   scopeOnlyBranchPolicyKind
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema schema.Schema
}

func newScopeOnlyTestHarness(t *testing.T, kind scopeOnlyBranchPolicyKind) scopeOnlyTestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	return scopeOnlyTestHarness{
		kind:   kind,
		r:      policytest.NewResource(kind.spec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()}),
		mock:   mock,
		schema: scopeOnlyTestSchema(t, kind),
	}
}

func (h scopeOnlyTestHarness) state(t *testing.T, m scopeOnlyBranchPolicyModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func scopeOnlyTestScopeOf(t *testing.T, m scopeOnlyBranchPolicyModel) []scopeModel {
	t.Helper()
	var settings []scopeOnlyBranchPolicySettingsModel
	require.False(t, m.Settings.ElementsAs(context.Background(), &settings, false).HasError())
	require.Len(t, settings, 1)
	var scopes []scopeModel
	require.False(t, settings[0].Scope.ElementsAs(context.Background(), &scopes, false).HasError())
	return scopes
}

func TestUnitScopeOnlyBranchPolicy_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	for name, kind := range scopeOnlyTestKinds {
		t.Run(name, func(t *testing.T) {
			h := newScopeOnlyTestHarness(t, kind)
			var sent *policy.PolicyConfiguration
			h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
					sent = a.Configuration
					return scopeOnlyTestAPI(kind, 41, 1, "refs/heads/main"), nil
				},
			)
			// A read straight after the write can serve the previous revision, so Create must not issue one.
			h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

			plan := h.state(t, scopeOnlyTestModel(t, "refs/heads/main"))
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
			h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			require.NotNil(t, sent)
			assert.Equal(t, kind.typeID, *sent.Type.Id)
			assert.True(t, *sent.IsEnabled)
			assert.False(t, *sent.IsBlocking)
			require.NotNil(t, sent.IsEnterpriseManaged)
			assert.True(t, *sent.IsEnterpriseManaged)
			scope := sent.Settings.(map[string]interface{})["scope"].([]map[string]interface{})
			require.Len(t, scope, 1)
			assert.Equal(t, "refs/heads/main", scope[0]["refName"])
			assert.Equal(t, "Exact", scope[0]["matchKind"])
			assert.Nil(t, scope[0]["repositoryId"], "an empty repository_id is sent as null (every repository)")

			var got scopeOnlyBranchPolicyModel
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			assert.Equal(t, "41", got.ID.ValueString())
			assert.EqualValues(t, 1, got.Revision.ValueInt64())
			assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
			assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
			assert.True(t, got.IsEnterpriseManaged.ValueBool())
			scopes := scopeOnlyTestScopeOf(t, got)
			require.Len(t, scopes, 1)
			assert.Equal(t, "refs/heads/main", scopes[0].RepositoryRef.ValueString())
		})
	}
}

func TestUnitScopeOnlyBranchPolicy_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	for name, kind := range scopeOnlyTestKinds {
		t.Run(name, func(t *testing.T) {
			h := newScopeOnlyTestHarness(t, kind)
			written := scopeOnlyTestAPI(kind, 41, 2, "refs/heads/release")
			// The service stamps createdDate with the time of the write, not of creation.
			written.CreatedDate = &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 45, 0, 0, time.UTC)}
			var sentID *int
			h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
					sentID = a.ConfigurationId
					return written, nil
				},
			)
			// The stale-read case: a read after the write would serve revision 1, so none may be issued.
			h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

			prior := scopeOnlyTestModel(t, "refs/heads/main")
			prior.ID = types.StringValue("41")
			prior.Revision = types.Int64Value(1)
			prior.CreatedBy = types.StringValue("Ada Lovelace")
			prior.CreatedDate = types.StringValue("2026-12-04T09:30:00Z")
			next := scopeOnlyTestModel(t, "refs/heads/release")
			next.ID = types.StringUnknown()
			next.IsEnterpriseManaged = types.BoolValue(true)

			plan := h.state(t, next)
			resp := &resource.UpdateResponse{State: h.state(t, prior)}
			h.r.Update(context.Background(), resource.UpdateRequest{
				Plan:  tfsdk.Plan{Schema: h.schema, Raw: plan.Raw},
				State: h.state(t, prior),
			}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			require.NotNil(t, sentID)
			assert.Equal(t, 41, *sentID)

			var got scopeOnlyBranchPolicyModel
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			assert.Equal(t, "41", got.ID.ValueString())
			assert.EqualValues(t, 2, got.Revision.ValueInt64(), "revision comes from the write response")
			assert.Equal(t, "2026-12-04T09:45:00Z", got.CreatedDate.ValueString())
			assert.Equal(t, "refs/heads/release", scopeOnlyTestScopeOf(t, got)[0].RepositoryRef.ValueString())
		})
	}
}

func TestUnitScopeOnlyBranchPolicy_Read_NotFoundRemovesAndOtherErrorsSurface(t *testing.T) {
	for name, kind := range scopeOnlyTestKinds {
		t.Run(name, func(t *testing.T) {
			prior := scopeOnlyTestModel(t, "refs/heads/main")
			prior.ID = types.StringValue("41")
			read := func(t *testing.T, h scopeOnlyTestHarness) *resource.ReadResponse {
				resp := &resource.ReadResponse{State: h.state(t, prior)}
				h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
				return resp
			}
			t.Run("404 removes the resource", func(t *testing.T) {
				h := newScopeOnlyTestHarness(t, kind)
				code := 404
				h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
				resp := read(t, h)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				assert.True(t, resp.State.Raw.IsNull())
			})
			t.Run("a soft-deleted configuration removes the resource", func(t *testing.T) {
				h := newScopeOnlyTestHarness(t, kind)
				gone := scopeOnlyTestAPI(kind, 41, 3, "refs/heads/main")
				gone.IsDeleted = boolPtr(true)
				h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(gone, nil)
				resp := read(t, h)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				assert.True(t, resp.State.Raw.IsNull())
			})
			t.Run("a 500 is a diagnostic and keeps the state", func(t *testing.T) {
				h := newScopeOnlyTestHarness(t, kind)
				code := 500
				h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
				resp := read(t, h)
				require.True(t, resp.Diagnostics.HasError())
				assert.False(t, resp.State.Raw.IsNull())
			})
			t.Run("a configuration of another type is a diagnostic", func(t *testing.T) {
				h := newScopeOnlyTestHarness(t, kind)
				other := scopeOnlyTestAPI(kind, 41, 1, "refs/heads/main")
				otherType := MinReviewerCount
				other.Type = &policy.PolicyTypeRef{Id: &otherType}
				h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(other, nil)
				assert.True(t, read(t, h).Diagnostics.HasError())
			})
			t.Run("a read is project and configuration scoped", func(t *testing.T) {
				h := newScopeOnlyTestHarness(t, kind)
				h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, a policy.GetPolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
						assert.Equal(t, scopeOnlyTestProject, *a.Project)
						assert.Equal(t, 41, *a.ConfigurationId)
						return scopeOnlyTestAPI(kind, 41, 4, "refs/heads/main"), nil
					},
				)
				resp := read(t, h)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				var got scopeOnlyBranchPolicyModel
				require.False(t, resp.State.Get(context.Background(), &got).HasError())
				assert.EqualValues(t, 4, got.Revision.ValueInt64())
			})
		})
	}
}

func TestUnitScopeOnlyBranchPolicy_Delete_ToleratesGoneAndSurfacesOtherErrors(t *testing.T) {
	for name, kind := range scopeOnlyTestKinds {
		t.Run(name, func(t *testing.T) {
			prior := scopeOnlyTestModel(t, "refs/heads/main")
			prior.ID = types.StringValue("41")
			del := func(h scopeOnlyTestHarness) *resource.DeleteResponse {
				resp := &resource.DeleteResponse{State: h.state(t, prior)}
				h.r.Delete(context.Background(), resource.DeleteRequest{State: h.state(t, prior)}, resp)
				return resp
			}
			h := newScopeOnlyTestHarness(t, kind)
			h.mock.EXPECT().DeletePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil)
			assert.False(t, del(h).Diagnostics.HasError())

			h = newScopeOnlyTestHarness(t, kind)
			code := 404
			h.mock.EXPECT().DeletePolicyConfiguration(gomock.Any(), gomock.Any()).Return(azuredevops.WrappedError{StatusCode: &code})
			assert.False(t, del(h).Diagnostics.HasError(), "already deleted is not an error")

			h = newScopeOnlyTestHarness(t, kind)
			code = 500
			h.mock.EXPECT().DeletePolicyConfiguration(gomock.Any(), gomock.Any()).Return(azuredevops.WrappedError{StatusCode: &code})
			assert.True(t, del(h).Diagnostics.HasError())
		})
	}
}

func TestUnitScopeOnlyBranchPolicy_Expand_Rules(t *testing.T) {
	for name, kind := range scopeOnlyTestKinds {
		t.Run(name, func(t *testing.T) {
			m := scopeOnlyTestModel(t, "refs/heads/main")
			m.IsEnterpriseManaged = types.BoolUnknown()
			pc, project, diags := expandScopeOnlyBranchPolicy(context.Background(), kind, &m)
			require.False(t, diags.HasError(), "%v", diags)
			assert.Equal(t, scopeOnlyTestProject, *project)
			assert.Nil(t, pc.IsEnterpriseManaged, "an unset flag keeps the service's value")
			assert.Nil(t, pc.Id, "a plan without an id is a create")

			m.IsEnterpriseManaged = types.BoolValue(false)
			m.ID = types.StringValue("41")
			pc, _, diags = expandScopeOnlyBranchPolicy(context.Background(), kind, &m)
			require.False(t, diags.HasError(), "%v", diags)
			require.NotNil(t, pc.IsEnterpriseManaged)
			assert.False(t, *pc.IsEnterpriseManaged)
			assert.Equal(t, 41, *pc.Id)

			m.ID = types.StringValue("not-a-number")
			_, _, diags = expandScopeOnlyBranchPolicy(context.Background(), kind, &m)
			assert.True(t, diags.HasError(), "a malformed id is reported, not dropped")

			m.ID = types.StringUnknown()
			m.Settings = types.ListValueMust(types.ObjectType{AttrTypes: scopeOnlyBranchPolicySettingsAttrTypes()}, nil)
			_, _, diags = expandScopeOnlyBranchPolicy(context.Background(), kind, &m)
			assert.True(t, diags.HasError(), "no settings block is reported")

			m.Settings = scopeOnlyTestSettings(t, scopeOnlyTestScope(t, "22222222-2222-2222-2222-222222222222", "refs/heads/main", "DefaultBranch"))
			_, _, diags = expandScopeOnlyBranchPolicy(context.Background(), kind, &m)
			assert.True(t, diags.HasError(), "DefaultBranch with a repository or ref is reported")
		})
	}
}

func TestUnitScopeOnlyBranchPolicy_Flatten_RefusesWhatItCannotRead(t *testing.T) {
	for name, kind := range scopeOnlyTestKinds {
		t.Run(name, func(t *testing.T) {
			var m scopeOnlyBranchPolicyModel
			noID := scopeOnlyTestAPI(kind, 41, 1, "refs/heads/main")
			noID.Id = nil
			assert.True(t, flattenScopeOnlyBranchPolicy(context.Background(), kind, &m, noID, scopeOnlyTestProject).HasError())
			assert.True(t, flattenScopeOnlyBranchPolicy(context.Background(), kind, &m, nil, scopeOnlyTestProject).HasError())
			untyped := scopeOnlyTestAPI(kind, 41, 1, "refs/heads/main")
			untyped.Type = nil
			assert.True(t, flattenScopeOnlyBranchPolicy(context.Background(), kind, &m, untyped, scopeOnlyTestProject).HasError())

			bare := scopeOnlyTestAPI(kind, 41, 1, "refs/heads/main")
			bare.Revision, bare.CreatedBy, bare.CreatedDate, bare.IsEnterpriseManaged, bare.Settings = nil, nil, nil, nil, nil
			require.False(t, flattenScopeOnlyBranchPolicy(context.Background(), kind, &m, bare, scopeOnlyTestProject).HasError())
			assert.True(t, m.Revision.IsNull())
			assert.Equal(t, "", m.CreatedBy.ValueString())
			assert.Equal(t, "", m.CreatedDate.ValueString())
			assert.False(t, m.IsEnterpriseManaged.ValueBool())
			assert.Empty(t, scopeOnlyTestScopeOf(t, m), "no scope in the settings reads as an empty scope")
		})
	}
}

func TestUnitScopeOnlyBranchPolicy_Schema(t *testing.T) {
	for name, kind := range scopeOnlyTestKinds {
		t.Run(name, func(t *testing.T) {
			s := scopeOnlyTestSchema(t, kind)
			for _, attr := range []string{"revision", "created_by", "created_date", "id"} {
				a := s.Attributes[attr]
				require.NotNil(t, a, attr)
				assert.True(t, a.IsComputed(), attr)
				assert.False(t, a.IsOptional(), attr)
			}
			a := s.Attributes["is_enterprise_managed"]
			require.NotNil(t, a)
			assert.True(t, a.IsOptional() && a.IsComputed())
			assert.True(t, s.Attributes["project_id"].IsRequired())

			settings, ok := s.Blocks["settings"].(schema.ListNestedBlock)
			require.True(t, ok)
			require.NotEmpty(t, settings.Validators, "settings is validated: exactly one block")
			scopeBlock, ok := settings.NestedObject.Blocks["scope"].(schema.ListNestedBlock)
			require.True(t, ok)

			matchType, ok := scopeBlock.NestedObject.Attributes["match_type"].(schema.StringAttribute)
			require.True(t, ok)
			runMatch := func(v types.String) bool {
				for _, val := range matchType.Validators {
					var resp validator.StringResponse
					val.ValidateString(context.Background(), validator.StringRequest{ConfigValue: v}, &resp)
					if resp.Diagnostics.HasError() {
						return false
					}
				}
				return true
			}
			for _, ok := range []string{"Exact", "Prefix", "DefaultBranch"} {
				assert.True(t, runMatch(types.StringValue(ok)), ok)
			}
			for _, bad := range []string{"exact", "Glob", ""} {
				assert.False(t, runMatch(types.StringValue(bad)), "%q", bad)
			}
			assert.True(t, runMatch(types.StringUnknown()))
			assert.True(t, runMatch(types.StringNull()))

			var meta resource.MetadataResponse
			policybase.NewResource(kind.spec).Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, "betterado"+kind.resourceSuffix, meta.TypeName)
		})
	}
}

func TestUnitScopeOnlyBranchPolicy_TypeNames(t *testing.T) {
	var rmeta resource.MetadataResponse
	NewCopilotCodeReviewResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &rmeta)
	assert.Equal(t, "betterado_branch_policy_copilot_code_review", rmeta.TypeName)
	NewProofOfPresenceResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &rmeta)
	assert.Equal(t, "betterado_branch_policy_proof_of_presence", rmeta.TypeName)

	var dmeta datasource.MetadataResponse
	NewCopilotCodeReviewDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &dmeta)
	assert.Equal(t, "betterado_branch_policy_copilot_code_review", dmeta.TypeName)
	NewProofOfPresenceDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &dmeta)
	assert.Equal(t, "betterado_branch_policy_proof_of_presence", dmeta.TypeName)

	assert.Equal(t, "6b227907-7d27-46ea-841a-7f6fe96eef5c", CopilotCodeReview.String())
	assert.Equal(t, "67ed70bd-2a6b-4006-af44-be590463f46d", ProofOfPresence.String())
}

// ── the data source ──────────────────────────────────────────────────────────

func scopeOnlyTestDataSource(t *testing.T, kind scopeOnlyBranchPolicyKind) (datasource.DataSource, *azdosdkmocks.MockPolicyClient, datasource.SchemaResponse) {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	ds := policytest.NewDataSource(kind.spec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	var sresp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	return ds, mock, sresp
}

func scopeOnlyTestDataRead(t *testing.T, ds datasource.DataSource, sresp datasource.SchemaResponse, id string) *datasource.ReadResponse {
	t.Helper()
	in := scopeOnlyBranchPolicyModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(scopeOnlyTestProject),
		Enabled: types.BoolNull(), Blocking: types.BoolNull(), IsEnterpriseManaged: types.BoolNull(),
		Revision: types.Int64Null(), CreatedBy: types.StringNull(), CreatedDate: types.StringNull(),
		Settings: types.ListNull(types.ObjectType{AttrTypes: scopeOnlyBranchPolicySettingsAttrTypes()}),
	}
	st := tfsdk.State{Schema: sresp.Schema}
	require.False(t, st.Set(context.Background(), &in).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: st.Raw}}, resp)
	return resp
}

func TestUnitScopeOnlyBranchPolicyDataSource_DecodesTheSameAttributesAsTheResource(t *testing.T) {
	for name, kind := range scopeOnlyTestKinds {
		t.Run(name, func(t *testing.T) {
			ds, mock, sresp := scopeOnlyTestDataSource(t, kind)
			mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(scopeOnlyTestAPI(kind, 41, 5, "refs/heads/main"), nil)
			resp := scopeOnlyTestDataRead(t, ds, sresp, "41")
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got scopeOnlyBranchPolicyModel
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			assert.Equal(t, "41", got.ID.ValueString())
			assert.True(t, got.Enabled.ValueBool())
			assert.False(t, got.Blocking.ValueBool())
			assert.True(t, got.IsEnterpriseManaged.ValueBool())
			assert.EqualValues(t, 5, got.Revision.ValueInt64())
			assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
			scopes := scopeOnlyTestScopeOf(t, got)
			require.Len(t, scopes, 1)
			assert.Equal(t, "refs/heads/main", scopes[0].RepositoryRef.ValueString())
			assert.Equal(t, "Exact", scopes[0].MatchType.ValueString())
		})
	}
}

func TestUnitScopeOnlyBranchPolicyDataSource_RefusesBadInput(t *testing.T) {
	for name, kind := range scopeOnlyTestKinds {
		t.Run(name, func(t *testing.T) {
			other := scopeOnlyTestAPI(kind, 41, 1, "refs/heads/main")
			otherType := MinReviewerCount
			other.Type = &policy.PolicyTypeRef{Id: &otherType}
			untyped := scopeOnlyTestAPI(kind, 41, 1, "refs/heads/main")
			untyped.Type = nil
			deleted := scopeOnlyTestAPI(kind, 41, 1, "refs/heads/main")
			deleted.IsDeleted = boolPtr(true)

			for caseName, pc := range map[string]*policy.PolicyConfiguration{
				"another policy type": other, "no type": untyped, "deleted": deleted, "nil": nil,
			} {
				t.Run(caseName, func(t *testing.T) {
					ds, mock, sresp := scopeOnlyTestDataSource(t, kind)
					mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, nil)
					assert.True(t, scopeOnlyTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
				})
			}
			t.Run("not found", func(t *testing.T) {
				ds, mock, sresp := scopeOnlyTestDataSource(t, kind)
				code := 404
				mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
				resp := scopeOnlyTestDataRead(t, ds, sresp, "41")
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
			})
			t.Run("server error", func(t *testing.T) {
				ds, mock, sresp := scopeOnlyTestDataSource(t, kind)
				code := 500
				mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
				assert.True(t, scopeOnlyTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
			})
			t.Run("id is not an integer", func(t *testing.T) {
				ds, _, sresp := scopeOnlyTestDataSource(t, kind)
				assert.True(t, scopeOnlyTestDataRead(t, ds, sresp, "abc").Diagnostics.HasError())
			})
		})
	}
}
