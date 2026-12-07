//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const groupEntitlementTestRuleUpdated = "2026-12-05T10:11:12.5Z"

func groupEntitlementTestRule(t *testing.T, updated string) *licensingrule.GroupLicensingRule {
	t.Helper()
	rule := &licensingrule.GroupLicensingRule{LicenseRule: &licensingrule.LicenseRule{}}
	if updated != "" {
		ts, err := time.Parse(time.RFC3339Nano, updated)
		require.NoError(t, err)
		rule.LicenseRule.LastUpdated = &azuredevops.Time{Time: ts}
	}
	return rule
}

func groupEntitlementReadRule(t *testing.T, env groupEntitlementTestEnv) (resource.ReadResponse, groupEntitlementModel) {
	t.Helper()
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(groupEntitlementTestEntitlement(t), nil)
	state := groupEntitlementCurrentState(t)
	resp := resource.ReadResponse{State: groupEntitlementTestState(t, state)}
	env.res.Read(context.Background(), resource.ReadRequest{State: groupEntitlementTestState(t, state)}, &resp)
	var got groupEntitlementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestGroupEntitlementRule_ReadFillsLastUpdatedFromTheGroupsRule(t *testing.T) {
	env := groupEntitlementNewRuleTestEnv(t)
	env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a licensingrule.GetGroupLicensingRuleArgs) (*licensingrule.GroupLicensingRule, error) {
			require.Equal(t, "vssgp.AAAA", *a.SubjectDescriptor, "the rule is read for the group's descriptor")
			return groupEntitlementTestRule(t, groupEntitlementTestRuleUpdated), nil
		},
	)

	resp, got := groupEntitlementReadRule(t, env)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, groupEntitlementTestRuleUpdated, got.LastUpdated.ValueString())
	require.Equal(t, "none", got.GitHubLicenseType.ValueString())
}

func TestGroupEntitlementRule_ReadNormalisesTheTimestampToUTC(t *testing.T) {
	env := groupEntitlementNewRuleTestEnv(t)
	rule := groupEntitlementTestRule(t, "2026-12-05T12:11:12+02:00")
	env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).Return(rule, nil)

	resp, got := groupEntitlementReadRule(t, env)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "2026-12-05T10:11:12Z", got.LastUpdated.ValueString())
}

// A group that has no licensing rule: the service answers 404 and the Read
// still succeeds, with last_updated null.
func TestGroupEntitlementRule_ReadWithoutARuleLeavesLastUpdatedNull(t *testing.T) {
	env := groupEntitlementNewRuleTestEnv(t)
	env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: groupEntitlementTestIntPtr(http.StatusNotFound)})

	resp, got := groupEntitlementReadRule(t, env)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.True(t, got.LastUpdated.IsNull())
	require.Equal(t, groupEntitlementTestID, got.ID.ValueString(), "the resource stays")
}

// A rule that comes back empty (no body, no licence rule, no timestamp) is the
// same: null, not an error.
func TestGroupEntitlementRule_ReadWithAnEmptyRuleLeavesLastUpdatedNull(t *testing.T) {
	for name, rule := range map[string]*licensingrule.GroupLicensingRule{
		"nil rule":        nil,
		"no licence rule": {},
		"no last updated": {LicenseRule: &licensingrule.LicenseRule{}},
		"only extensions": {ExtensionRules: &[]licensingrule.ExtensionRule{{}}},
	} {
		env := groupEntitlementNewRuleTestEnv(t)
		env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).Return(rule, nil)
		resp, got := groupEntitlementReadRule(t, env)
		require.False(t, resp.Diagnostics.HasError(), "%s: %v", name, resp.Diagnostics)
		require.True(t, got.LastUpdated.IsNull(), name)
	}
}

// Any other failure of the rule read is returned and the state is kept.
func TestGroupEntitlementRule_ReadErrorsOtherThanNotFoundAreReturned(t *testing.T) {
	for name, rerr := range map[string]error{
		"plain error": errors.New("boom"),
		"500":         azuredevops.WrappedError{StatusCode: groupEntitlementTestIntPtr(http.StatusInternalServerError)},
	} {
		env := groupEntitlementNewRuleTestEnv(t)
		env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).Return(nil, rerr)
		resp, _ := groupEntitlementReadRule(t, env)
		require.True(t, resp.Diagnostics.HasError(), name)
		require.Contains(t, resp.Diagnostics[0].Detail(), "licensing rule of group vssgp.AAAA", name)
		require.False(t, resp.State.Raw.IsNull(), "%s: an error must not drop the state", name)
	}
}

// A token that may manage the group entitlement but may not read its licensing
// rule keeps a working resource: the refusal is reported as a warning, never
// silently, and last_updated is null.
func TestGroupEntitlementRule_ReadRefusedIsAWarningAndLeavesLastUpdatedNull(t *testing.T) {
	for name, status := range map[string]int{"401": http.StatusUnauthorized, "403": http.StatusForbidden} {
		env := groupEntitlementNewRuleTestEnv(t)
		env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).
			Return(nil, azuredevops.WrappedError{StatusCode: groupEntitlementTestIntPtr(status)})
		resp, got := groupEntitlementReadRule(t, env)
		require.False(t, resp.Diagnostics.HasError(), name)
		require.Equal(t, 1, resp.Diagnostics.WarningsCount(), name)
		require.Contains(t, resp.Diagnostics[0].Detail(), "licensing rule of group vssgp.AAAA", name)
		require.True(t, got.LastUpdated.IsNull(), name)
	}
}

func TestGroupEntitlementRule_ReadWithoutARuleClientIsAnError(t *testing.T) {
	env := groupEntitlementNewRuleTestEnv(t)
	env.res.client = &client.AggregatedClient{MemberEntitleManagementClient: env.mems, Ctx: context.Background()}
	resp, _ := groupEntitlementReadRule(t, env)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics[0].Detail(), "licensing rule client is not configured")
}

func TestGroupEntitlementRule_CreateReadsTheRuleOfTheNewGroup(t *testing.T) {
	env := groupEntitlementNewRuleTestEnv(t)
	env.mems.EXPECT().AddGroupEntitlement(gomock.Any(), gomock.Any()).Return(groupEntitlementOKResult(groupEntitlementTestEntitlement(t)), nil)
	env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a licensingrule.GetGroupLicensingRuleArgs) (*licensingrule.GroupLicensingRule, error) {
			require.Equal(t, "vssgp.AAAA", *a.SubjectDescriptor)
			return groupEntitlementTestRule(t, groupEntitlementTestRuleUpdated), nil
		},
	)

	resp := &resource.CreateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
	env.res.Create(context.Background(), resource.CreateRequest{Plan: groupEntitlementTestPlan(t, groupEntitlementPlannedCreate())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got groupEntitlementModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, groupEntitlementTestRuleUpdated, got.LastUpdated.ValueString())
	require.False(t, got.LastUpdated.IsUnknown())
	require.False(t, got.GitHubLicenseType.IsUnknown())
}

func TestGroupEntitlementRule_CreateWithoutARuleLeavesLastUpdatedNullNotUnknown(t *testing.T) {
	env := groupEntitlementNewTestEnv(t) // every rule read answers 404
	env.mems.EXPECT().AddGroupEntitlement(gomock.Any(), gomock.Any()).Return(groupEntitlementOKResult(groupEntitlementTestEntitlement(t)), nil)

	resp := &resource.CreateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
	env.res.Create(context.Background(), resource.CreateRequest{Plan: groupEntitlementTestPlan(t, groupEntitlementPlannedCreate())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got groupEntitlementModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.True(t, got.LastUpdated.IsNull())
}

func TestGroupEntitlementRule_UpdateReadsTheRuleAgain(t *testing.T) {
	env := groupEntitlementNewRuleTestEnv(t)
	state := groupEntitlementCurrentState(t)
	plan := state
	plan.MsdnLicenseType = types.StringUnknown()
	plan.LastUpdated = types.StringUnknown()
	plan.GitHubLicenseType = types.StringUnknown()
	plan.RuleOption = types.StringValue("testApplyGroupRule")
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(groupEntitlementTestEntitlement(t), nil)
	env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).Return(groupEntitlementTestRule(t, groupEntitlementTestRuleUpdated), nil)

	resp := &resource.UpdateResponse{State: groupEntitlementTestState(t, state)}
	env.res.Update(context.Background(), resource.UpdateRequest{Plan: groupEntitlementTestPlan(t, plan), State: groupEntitlementTestState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got groupEntitlementModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, groupEntitlementTestRuleUpdated, got.LastUpdated.ValueString())
}

func TestGroupEntitlementRule_ImportReadsTheRule(t *testing.T) {
	env := groupEntitlementNewRuleTestEnv(t)
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(groupEntitlementTestEntitlement(t), nil)
	env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).Return(groupEntitlementTestRule(t, groupEntitlementTestRuleUpdated), nil)
	resp := &resource.ImportStateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
	env.res.ImportState(context.Background(), resource.ImportStateRequest{ID: groupEntitlementTestID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupEntitlementModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, groupEntitlementTestRuleUpdated, got.LastUpdated.ValueString())
}

func TestGroupEntitlementFlatten_GitHubLicenseType(t *testing.T) {
	enterprise := licensing.GitHubLicenseTypeValues.Enterprise
	ge := groupEntitlementTestEntitlement(t)
	ge.LicenseRule.GitHubLicenseType = &enterprise
	model := groupEntitlementImportModel(groupEntitlementTestID)
	require.False(t, flattenGroupEntitlementFramework(&model, ge).HasError())
	require.Equal(t, "enterprise", model.GitHubLicenseType.ValueString())

	// absent from the service's answer: null, even when the plan left it unknown
	ge.LicenseRule.GitHubLicenseType = nil
	model.GitHubLicenseType = types.StringUnknown()
	require.False(t, flattenGroupEntitlementFramework(&model, ge).HasError())
	require.True(t, model.GitHubLicenseType.IsNull())

	// no licence rule at all
	model.GitHubLicenseType = types.StringUnknown()
	require.False(t, flattenGroupEntitlementFramework(&model, &memberentitlementmanagement.GroupEntitlement{}).HasError())
	require.True(t, model.GitHubLicenseType.IsNull())
}
