//go:build all || tokenrevocation

package tokenrevocation

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tokenrevocationrules"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tokenRevocationRuleFake is an in-memory revocation rules service. A rule it
// creates is hidden from the first staleLists lists, as the eventually
// consistent service can do, and is reported with serverScopes and
// serverCutoff when those are set.
type tokenRevocationRuleFake struct {
	rules        []tokenrevocationrules.Rule
	created      []tokenrevocationrules.NewRule
	deleted      []string
	staleLists   int
	listCalls    int
	serverScopes string
	serverCutoff string
	listErr      error
	createErr    error
	deleteErr    error
	hidden       []tokenrevocationrules.Rule
}

func (f *tokenRevocationRuleFake) ListRevocationRules(context.Context) ([]tokenrevocationrules.Rule, error) {
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	if f.staleLists > 0 && len(f.hidden) > 0 {
		f.staleLists--
		return append([]tokenrevocationrules.Rule(nil), f.rules...), nil
	}
	f.rules = append(f.rules, f.hidden...)
	f.hidden = nil
	return append([]tokenrevocationrules.Rule(nil), f.rules...), nil
}

func (f *tokenRevocationRuleFake) CreateRevocationRule(_ context.Context, rule tokenrevocationrules.NewRule) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.created = append(f.created, rule)
	made := tokenrevocationrules.Rule{ID: "rule-" + string(rune('a'+len(f.created))), Scopes: rule.Scopes, CreatedBefore: "2026-03-04T05:06:07Z"}
	if f.serverScopes != "" {
		made.Scopes = f.serverScopes
	}
	if rule.CreatedBefore != nil {
		made.CreatedBefore = rule.CreatedBefore.UTC().Format(time.RFC3339Nano)
	}
	if f.serverCutoff != "" {
		made.CreatedBefore = f.serverCutoff
	}
	f.hidden = append(f.hidden, made)
	return nil
}

func (f *tokenRevocationRuleFake) DeleteRevocationRule(_ context.Context, id string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, id)
	return nil
}

func tokenRevocationRuleTestResource(f *tokenRevocationRuleFake) *TokenRevocationRuleResource {
	return &TokenRevocationRuleResource{client: &client.AggregatedClient{TokenRevocationRulesClient: f, Ctx: context.Background()}}
}

func tokenRevocationRuleFastSettle(t *testing.T, timeout time.Duration) {
	t.Helper()
	oldTimeout, oldInterval := tokenRevocationRuleSettleTimeout, tokenRevocationRuleSettleInterval
	tokenRevocationRuleSettleTimeout, tokenRevocationRuleSettleInterval = timeout, time.Millisecond
	t.Cleanup(func() { tokenRevocationRuleSettleTimeout, tokenRevocationRuleSettleInterval = oldTimeout, oldInterval })
}

func tokenRevocationRuleSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewTokenRevocationRuleResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, resp.Schema.ValidateImplementation(context.Background()))
	return resp
}

func tokenRevocationRuleNullRaw(t *testing.T) tftypes.Value {
	t.Helper()
	return tftypes.NewValue(tokenRevocationRuleSchema(t).Schema.Type().TerraformType(context.Background()), nil)
}

func tokenRevocationRulePlanOf(t *testing.T, m tokenRevocationRuleModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: tokenRevocationRuleSchema(t).Schema, Raw: tokenRevocationRuleNullRaw(t)}
	require.False(t, plan.Set(context.Background(), m).HasError())
	return plan
}

func tokenRevocationRuleStateOf(t *testing.T, m tokenRevocationRuleModel) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: tokenRevocationRuleSchema(t).Schema, Raw: tokenRevocationRuleNullRaw(t)}
	require.False(t, state.Set(context.Background(), m).HasError())
	return state
}

// tokenRevocationRuleCreatePlan is the plan of a create: the attributes the
// service sets are unknown, created_before is the given value or null.
func tokenRevocationRuleCreatePlan(scopes string, createdBefore types.String) tokenRevocationRuleModel {
	if createdBefore.IsNull() {
		createdBefore = types.StringUnknown()
	}
	return tokenRevocationRuleModel{ID: types.StringUnknown(), RuleID: types.StringUnknown(), Scopes: types.StringValue(scopes), CreatedBefore: createdBefore}
}

func tokenRevocationRuleCreate(t *testing.T, f *tokenRevocationRuleFake, plan tokenRevocationRuleModel) (*resource.CreateResponse, tokenRevocationRuleModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: tokenRevocationRuleSchema(t).Schema, Raw: tokenRevocationRuleNullRaw(t)}}
	tokenRevocationRuleTestResource(f).Create(context.Background(), resource.CreateRequest{Plan: tokenRevocationRulePlanOf(t, plan)}, resp)
	var state tokenRevocationRuleModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func tokenRevocationRuleRead(t *testing.T, f *tokenRevocationRuleFake, prior tokenRevocationRuleModel) (*resource.ReadResponse, tokenRevocationRuleModel) {
	t.Helper()
	resp := &resource.ReadResponse{State: tokenRevocationRuleStateOf(t, prior)}
	tokenRevocationRuleTestResource(f).Read(context.Background(), resource.ReadRequest{State: tokenRevocationRuleStateOf(t, prior)}, resp)
	var state tokenRevocationRuleModel
	if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func TestTokenRevocationRule_Schema(t *testing.T) {
	attrs := tokenRevocationRuleSchema(t).Schema.Attributes
	assert.True(t, attrs["scopes"].IsRequired())
	assert.True(t, attrs["created_before"].IsOptional() && attrs["created_before"].IsComputed())
	for _, name := range []string{"id", "rule_id"} {
		assert.True(t, attrs[name].IsComputed() && !attrs[name].IsOptional(), "%s is computed only", name)
	}
}

func TestTokenRevocationRule_Metadata(t *testing.T) {
	var resp resource.MetadataResponse
	NewTokenRevocationRuleResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_token_revocation_rule", resp.TypeName)
}

func TestTokenRevocationRule_ScopesValidator(t *testing.T) {
	scopes := tokenRevocationRuleSchema(t).Schema.Attributes["scopes"]
	validate := func(value string) bool {
		var failed bool
		for _, v := range scopes.(interface{ StringValidators() []validator.String }).StringValidators() {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return !failed
	}
	for _, ok := range []string{"vso.code", "vso.code vso.build", "vso.code_write vso.work_full vso.build"} {
		assert.True(t, validate(ok), "accepts %q", ok)
	}
	for _, bad := range []string{"", " ", " vso.code", "vso.code ", "vso.code  vso.build", "vso.code\tvso.build", "vso.code\nvso.build"} {
		assert.False(t, validate(bad), "rejects %q", bad)
	}
}

func TestTokenRevocationRule_CreatedBeforeValidator(t *testing.T) {
	createdBefore := tokenRevocationRuleSchema(t).Schema.Attributes["created_before"]
	validate := func(value types.String) bool {
		var failed bool
		for _, v := range createdBefore.(interface{ StringValidators() []validator.String }).StringValidators() {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return !failed
	}
	for _, ok := range []string{"2026-01-02T03:04:05Z", "2026-01-02T03:04:05.123456+02:00"} {
		assert.True(t, validate(types.StringValue(ok)), "accepts %q", ok)
	}
	assert.True(t, validate(types.StringNull()))
	assert.True(t, validate(types.StringUnknown()))
	for _, bad := range []string{"", "yesterday", "2026-01-02", "2026-01-02 03:04:05"} {
		assert.False(t, validate(types.StringValue(bad)), "rejects %q", bad)
	}
}

func TestTokenRevocationRule_Create_SendsTheScopesAndReadsTheRuleBack(t *testing.T) {
	tokenRevocationRuleFastSettle(t, time.Second)
	f := &tokenRevocationRuleFake{rules: []tokenrevocationrules.Rule{{ID: "rule-old", Scopes: "vso.code"}}}

	resp, state := tokenRevocationRuleCreate(t, f, tokenRevocationRuleCreatePlan("vso.code vso.build", types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.created, 1)
	assert.Equal(t, "vso.code vso.build", f.created[0].Scopes)
	assert.Nil(t, f.created[0].CreatedBefore, "a cutoff left out of the config is left out of the request")
	assert.Equal(t, "rule-b", state.ID.ValueString(), "the new rule, not the one that was there before")
	assert.Equal(t, "rule-b", state.RuleID.ValueString())
	assert.Equal(t, "vso.code vso.build", state.Scopes.ValueString())
	assert.Equal(t, "2026-03-04T05:06:07Z", state.CreatedBefore.ValueString(), "the cutoff the service chose is resolved, not left unknown")
}

func TestTokenRevocationRule_Create_SendsTheCutoff(t *testing.T) {
	tokenRevocationRuleFastSettle(t, time.Second)
	f := &tokenRevocationRuleFake{}

	resp, state := tokenRevocationRuleCreate(t, f, tokenRevocationRuleCreatePlan("vso.work", types.StringValue("2026-01-02T03:04:05+01:00")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.created, 1)
	require.NotNil(t, f.created[0].CreatedBefore)
	assert.True(t, f.created[0].CreatedBefore.Equal(time.Date(2026, 1, 2, 2, 4, 5, 0, time.UTC)))
	assert.Equal(t, "2026-01-02T03:04:05+01:00", state.CreatedBefore.ValueString(), "the state keeps the spelling of the config")
}

// The service lists the same scopes in another order and the cutoff in UTC:
// the state still holds what the config said, or the apply would fail with
// "inconsistent result after apply".
func TestTokenRevocationRule_Create_KeepsTheConfiguredSpellingWhenTheServiceRespells(t *testing.T) {
	tokenRevocationRuleFastSettle(t, time.Second)
	f := &tokenRevocationRuleFake{serverScopes: "vso.build vso.code"}

	resp, state := tokenRevocationRuleCreate(t, f, tokenRevocationRuleCreatePlan("vso.code vso.build", types.StringValue("2026-01-02T03:04:05+01:00")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "vso.code vso.build", state.Scopes.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05+01:00", state.CreatedBefore.ValueString())
}

// A read right after the write can miss the new rule: Create waits for it.
func TestTokenRevocationRule_Create_WaitsForAStaleList(t *testing.T) {
	tokenRevocationRuleFastSettle(t, 5*time.Second)
	f := &tokenRevocationRuleFake{staleLists: 4}

	resp, state := tokenRevocationRuleCreate(t, f, tokenRevocationRuleCreatePlan("vso.code", types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "rule-b", state.ID.ValueString())
	assert.Greater(t, f.listCalls, 4, "the list was repeated until the rule showed")
}

func TestTokenRevocationRule_Create_FailsClearlyWhenTheRuleNeverShows(t *testing.T) {
	tokenRevocationRuleFastSettle(t, 30*time.Millisecond)
	f := &tokenRevocationRuleFake{staleLists: 1 << 30}

	resp, _ := tokenRevocationRuleCreate(t, f, tokenRevocationRuleCreatePlan("vso.code", types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	detail := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, "did not list the new rule")
	assert.Contains(t, detail, "import it with its ID")
	assert.True(t, resp.State.Raw.IsNull(), "no state is stored for a rule that was not found")
}

func TestTokenRevocationRule_Create_StopsWhenTheContextIsDone(t *testing.T) {
	oldTimeout, oldInterval := tokenRevocationRuleSettleTimeout, tokenRevocationRuleSettleInterval
	tokenRevocationRuleSettleTimeout, tokenRevocationRuleSettleInterval = time.Hour, time.Hour
	t.Cleanup(func() { tokenRevocationRuleSettleTimeout, tokenRevocationRuleSettleInterval = oldTimeout, oldInterval })
	f := &tokenRevocationRuleFake{staleLists: 1 << 30}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: tokenRevocationRuleSchema(t).Schema, Raw: tokenRevocationRuleNullRaw(t)}}
	tokenRevocationRuleTestResource(f).Create(ctx, resource.CreateRequest{Plan: tokenRevocationRulePlanOf(t, tokenRevocationRuleCreatePlan("vso.code", types.StringNull()))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "context deadline exceeded")
}

func TestTokenRevocationRule_Create_ReturnsTheWriteError(t *testing.T) {
	f := &tokenRevocationRuleFake{createErr: errors.New("forbidden")}
	resp, _ := tokenRevocationRuleCreate(t, f, tokenRevocationRuleCreatePlan("vso.code", types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "forbidden")
}

func TestTokenRevocationRule_Create_WritesNothingWhenTheListFails(t *testing.T) {
	f := &tokenRevocationRuleFake{listErr: errors.New("no access")}
	resp, _ := tokenRevocationRuleCreate(t, f, tokenRevocationRuleCreatePlan("vso.code", types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Empty(t, f.created, "a rule that revokes tokens is not created when the rules cannot be listed first")
}

func TestTokenRevocationRule_NeedsAConfiguredClient(t *testing.T) {
	r := &TokenRevocationRuleResource{}
	create := &resource.CreateResponse{State: tfsdk.State{Schema: tokenRevocationRuleSchema(t).Schema, Raw: tokenRevocationRuleNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tokenRevocationRulePlanOf(t, tokenRevocationRuleCreatePlan("vso.code", types.StringNull()))}, create)
	assert.True(t, create.Diagnostics.HasError())

	read := &resource.ReadResponse{State: tokenRevocationRuleStateOf(t, tokenRevocationRuleModel{ID: types.StringValue("x")})}
	r.Read(context.Background(), resource.ReadRequest{State: tokenRevocationRuleStateOf(t, tokenRevocationRuleModel{ID: types.StringValue("x")})}, read)
	assert.True(t, read.Diagnostics.HasError())

	del := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: tokenRevocationRuleStateOf(t, tokenRevocationRuleModel{ID: types.StringValue("x")})}, del)
	assert.True(t, del.Diagnostics.HasError())
}

func TestTokenRevocationRule_Read_RefreshesFromTheList(t *testing.T) {
	f := &tokenRevocationRuleFake{rules: []tokenrevocationrules.Rule{
		{ID: "rule-1", Scopes: "vso.work"},
		{ID: "rule-2", Scopes: "vso.build vso.code", CreatedBefore: "2026-01-02T03:04:05Z"},
	}}
	resp, state := tokenRevocationRuleRead(t, f, tokenRevocationRuleModel{ID: types.StringValue("rule-2"), RuleID: types.StringValue("rule-2"), Scopes: types.StringValue("vso.code vso.build"), CreatedBefore: types.StringValue("2026-01-02T04:04:05+01:00")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "rule-2", state.ID.ValueString())
	assert.Equal(t, "vso.code vso.build", state.Scopes.ValueString(), "the same scopes in another order do not show as a change")
	assert.Equal(t, "2026-01-02T04:04:05+01:00", state.CreatedBefore.ValueString(), "the same instant does not show as a change")
}

func TestTokenRevocationRule_Read_ReportsADriftedRule(t *testing.T) {
	f := &tokenRevocationRuleFake{rules: []tokenrevocationrules.Rule{{ID: "rule-1", Scopes: "vso.work", CreatedBefore: "2026-05-05T05:05:05Z"}}}
	resp, state := tokenRevocationRuleRead(t, f, tokenRevocationRuleModel{ID: types.StringValue("rule-1"), RuleID: types.StringValue("rule-1"), Scopes: types.StringValue("vso.code"), CreatedBefore: types.StringValue("2026-01-02T03:04:05Z")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "vso.work", state.Scopes.ValueString())
	assert.Equal(t, "2026-05-05T05:05:05Z", state.CreatedBefore.ValueString())
}

// After an import only the ID is known.
func TestTokenRevocationRule_Read_FillsInAnImportedRule(t *testing.T) {
	f := &tokenRevocationRuleFake{rules: []tokenrevocationrules.Rule{{ID: "rule-1", Scopes: "vso.work", CreatedBefore: "2026-05-05T05:05:05Z"}}}
	resp, state := tokenRevocationRuleRead(t, f, tokenRevocationRuleModel{ID: types.StringValue("rule-1")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "rule-1", state.RuleID.ValueString())
	assert.Equal(t, "vso.work", state.Scopes.ValueString())
	assert.Equal(t, "2026-05-05T05:05:05Z", state.CreatedBefore.ValueString())
}

func TestTokenRevocationRule_Read_RemovesARuleDeletedOutsideTerraform(t *testing.T) {
	f := &tokenRevocationRuleFake{rules: []tokenrevocationrules.Rule{{ID: "rule-other", Scopes: "vso.work"}}}
	resp, _ := tokenRevocationRuleRead(t, f, tokenRevocationRuleModel{ID: types.StringValue("rule-1"), RuleID: types.StringValue("rule-1"), Scopes: types.StringValue("vso.work"), CreatedBefore: types.StringValue("2026-01-02T03:04:05Z")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "the rule is gone from the list: removed from state")
}

func TestTokenRevocationRule_Read_DoesNotTreatAListErrorAsGone(t *testing.T) {
	f := &tokenRevocationRuleFake{listErr: errors.New("service unavailable")}
	resp, _ := tokenRevocationRuleRead(t, f, tokenRevocationRuleModel{ID: types.StringValue("rule-1"), RuleID: types.StringValue("rule-1"), Scopes: types.StringValue("vso.work"), CreatedBefore: types.StringValue("2026-01-02T03:04:05Z")})
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "state is kept")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service unavailable")
}

func tokenRevocationRuleDelete(t *testing.T, f *tokenRevocationRuleFake) *resource.DeleteResponse {
	t.Helper()
	resp := &resource.DeleteResponse{}
	tokenRevocationRuleTestResource(f).Delete(context.Background(), resource.DeleteRequest{State: tokenRevocationRuleStateOf(t, tokenRevocationRuleModel{
		ID: types.StringValue("rule-1"), RuleID: types.StringValue("rule-1"), Scopes: types.StringValue("vso.work"), CreatedBefore: types.StringValue("2026-01-02T03:04:05Z"),
	})}, resp)
	return resp
}

func TestTokenRevocationRule_Delete_DeletesExactlyThatRule(t *testing.T) {
	f := &tokenRevocationRuleFake{}
	resp := tokenRevocationRuleDelete(t, f)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{"rule-1"}, f.deleted)
}

func TestTokenRevocationRule_Delete_ARuleAlreadyGoneIsDeleted(t *testing.T) {
	status := http.StatusNotFound
	f := &tokenRevocationRuleFake{deleteErr: azuredevops.WrappedError{StatusCode: &status}}
	resp := tokenRevocationRuleDelete(t, f)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestTokenRevocationRule_Delete_ReturnsAnyOtherError(t *testing.T) {
	status := http.StatusForbidden
	f := &tokenRevocationRuleFake{deleteErr: azuredevops.WrappedError{StatusCode: &status}}
	resp := tokenRevocationRuleDelete(t, f)
	assert.True(t, resp.Diagnostics.HasError())

	f = &tokenRevocationRuleFake{deleteErr: errors.New("boom")}
	assert.True(t, tokenRevocationRuleDelete(t, f).Diagnostics.HasError())
}

func TestTokenRevocationRule_Update_IsNeverReached(t *testing.T) {
	resp := &resource.UpdateResponse{}
	tokenRevocationRuleTestResource(&tokenRevocationRuleFake{}).Update(context.Background(), resource.UpdateRequest{}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestTokenRevocationRule_ImportState(t *testing.T) {
	r := tokenRevocationRuleTestResource(&tokenRevocationRuleFake{})
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: tokenRevocationRuleSchema(t).Schema, Raw: tokenRevocationRuleNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: " rule-1 "}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "rule-1", id.ValueString())

	empty := &resource.ImportStateResponse{State: tfsdk.State{Schema: tokenRevocationRuleSchema(t).Schema, Raw: tokenRevocationRuleNullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "  "}, empty)
	assert.True(t, empty.Diagnostics.HasError())
}

func TestTokenRevocationRule_Configure_RejectsTheWrongProviderData(t *testing.T) {
	r := &TokenRevocationRuleResource{}
	resp := &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: "not a client"}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	resp = &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "no provider data yet is not an error")
}

func TestTokenRevocationRule_Equality(t *testing.T) {
	assert.True(t, tokenRevocationRuleScopesEqual("a b", "b  a"))
	assert.False(t, tokenRevocationRuleScopesEqual("a b", "a"))
	assert.True(t, tokenRevocationRuleTimesEqual("2026-01-02T03:04:05Z", "2026-01-02T04:04:05+01:00"))
	assert.False(t, tokenRevocationRuleTimesEqual("2026-01-02T03:04:05Z", "2026-01-02T03:04:06Z"))
	assert.True(t, tokenRevocationRuleTimesEqual("soon", "soon"), "text that is not a timestamp is compared as text")
	assert.False(t, tokenRevocationRuleTimesEqual("soon", "later"))
}
