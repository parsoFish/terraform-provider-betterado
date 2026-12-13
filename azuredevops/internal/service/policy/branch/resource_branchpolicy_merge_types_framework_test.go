//go:build all || resource_branchpolicy_merge_types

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
	r := policytest.NewResource(mergeTypesSpec, &client.AggregatedClient{PolicyClient: mock})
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

// ── policy-045..048: new attributes, state from the write's own response ─────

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
