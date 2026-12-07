//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const groupEntitlementTestID = "2e03ed0e-f3e9-4a15-a036-2e9b949e106e"

type groupEntitlementTestEnv struct {
	res   *GroupEntitlementResource
	mems  *azdosdkmocks.MockMemberentitlementmanagementClient
	graph *azdosdkmocks.MockGraphClient
	rules *azdosdkmocks.MockLicensingruleClient
}

// groupEntitlementNewTestEnv is an environment in which the group has no
// licensing rule: every rule read answers 404, so a test that does not care
// about the rule leaves last_updated null.
func groupEntitlementNewTestEnv(t *testing.T) groupEntitlementTestEnv {
	t.Helper()
	env := groupEntitlementNewRuleTestEnv(t)
	env.rules.EXPECT().GetGroupLicensingRule(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: groupEntitlementTestIntPtr(http.StatusNotFound)}).AnyTimes()
	return env
}

// groupEntitlementNewRuleTestEnv is the same environment with no expectation
// on the licensing rule client: the test sets its own.
func groupEntitlementNewRuleTestEnv(t *testing.T) groupEntitlementTestEnv {
	t.Helper()
	oldInterval, oldTimeout := groupEntitlementPollInterval, groupEntitlementPollTimeout
	groupEntitlementPollInterval, groupEntitlementPollTimeout = time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { groupEntitlementPollInterval, groupEntitlementPollTimeout = oldInterval, oldTimeout })

	ctrl := gomock.NewController(t)
	mems := azdosdkmocks.NewMockMemberentitlementmanagementClient(ctrl)
	g := azdosdkmocks.NewMockGraphClient(ctrl)
	rules := azdosdkmocks.NewMockLicensingruleClient(ctrl)
	return groupEntitlementTestEnv{
		res: &GroupEntitlementResource{client: &client.AggregatedClient{
			MemberEntitleManagementClient: mems, GraphClient: g, LicensingRuleClient: rules, Ctx: context.Background(),
		}},
		mems:  mems,
		graph: g,
		rules: rules,
	}
}

func groupEntitlementTestState(t *testing.T, model groupEntitlementModel) tfsdk.State {
	t.Helper()
	s := groupEntitlementTestSchema(t)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func groupEntitlementTestPlan(t *testing.T, model groupEntitlementModel) tfsdk.Plan {
	t.Helper()
	s := groupEntitlementTestSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &model).HasError())
	return plan
}

// groupEntitlementPlannedCreate is what Terraform plans for a vsts group: the
// configured values plus unknown for every computed attribute.
func groupEntitlementPlannedCreate() groupEntitlementModel {
	m := groupEntitlementImportModel("")
	m.ID = types.StringUnknown()
	m.DisplayName = types.StringValue("ops")
	m.Origin = types.StringUnknown()
	m.OriginID = types.StringUnknown()
	m.AccountLicenseType = types.StringValue("Basic")
	m.LicensingSource = types.StringValue("account")
	for _, s := range []*types.String{
		&m.Description, &m.MsdnLicenseType, &m.PrincipalName, &m.Descriptor, &m.SubjectKind,
		&m.Domain, &m.MailAddress, &m.AssignmentSource, &m.LicenseDisplayName, &m.LicenseStatus, &m.LicenseStatusMessage,
		&m.Status, &m.LastExecuted, &m.LastUpdated, &m.GitHubLicenseType,
	} {
		*s = types.StringUnknown()
	}
	m.IsDeleted = types.BoolUnknown()
	m.ProjectEntitlements = types.SetUnknown(types.ObjectType{AttrTypes: groupEntitlementProjectAttrTypes()})
	return m
}

func groupEntitlementOKResult(ge *memberentitlementmanagement.GroupEntitlement) *memberentitlementmanagement.GroupEntitlementOperationReference {
	ok := true
	return &memberentitlementmanagement.GroupEntitlementOperationReference{
		HaveResultsSucceeded: &ok,
		Results:              &[]memberentitlementmanagement.GroupOperationResult{{IsSuccess: &ok, Result: ge}},
	}
}

func TestGroupEntitlementCreate_StateComesFromTheWriteResponse(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	ge := groupEntitlementTestEntitlement(t)
	desc := "ops group"

	var sent memberentitlementmanagement.AddGroupEntitlementArgs
	env.mems.EXPECT().AddGroupEntitlement(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a memberentitlementmanagement.AddGroupEntitlementArgs) (*memberentitlementmanagement.GroupEntitlementOperationReference, error) {
			sent = a
			return groupEntitlementOKResult(ge), nil
		},
	)
	// no GetGroupEntitlement expectation: a read straight after the write must not be needed.

	plan := groupEntitlementPlannedCreate()
	plan.Description = types.StringValue(desc)
	plan.RuleOption = types.StringValue("testApplyGroupRule")
	resp := &resource.CreateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
	env.res.Create(context.Background(), resource.CreateRequest{Plan: groupEntitlementTestPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, desc, *sent.GroupEntitlement.Group.Description)
	require.Equal(t, licensingrule.RuleOptionValues.TestApplyGroupRule, *sent.RuleOption)
	require.Equal(t, "express", string(*sent.GroupEntitlement.LicenseRule.AccountLicenseType))

	var got groupEntitlementModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, groupEntitlementTestID, got.ID.ValueString())
	require.Equal(t, "Basic", got.AccountLicenseType.ValueString(), "configured spelling is kept")
	require.Equal(t, "vssgp.AAAA", got.Descriptor.ValueString())
	require.Equal(t, "testApplyGroupRule", got.RuleOption.ValueString())
}

func TestGroupEntitlementCreate_PollsWhenTheResponseIsIncomplete(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	id := uuid.MustParse(groupEntitlementTestID)
	env.mems.EXPECT().AddGroupEntitlement(gomock.Any(), gomock.Any()).Return(
		groupEntitlementOKResult(&memberentitlementmanagement.GroupEntitlement{Id: &id}), nil,
	)

	stale := &memberentitlementmanagement.GroupEntitlement{Id: &id} // no descriptor, no licence yet
	gomock.InOrder(
		env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: groupEntitlementTestIntPtr(http.StatusNotFound)}),
		env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(stale, nil),
		env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(groupEntitlementTestEntitlement(t), nil),
	)

	resp := &resource.CreateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
	env.res.Create(context.Background(), resource.CreateRequest{Plan: groupEntitlementTestPlan(t, groupEntitlementPlannedCreate())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got groupEntitlementModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, "vssgp.AAAA", got.Descriptor.ValueString())
}

func TestGroupEntitlementCreate_TimesOutWithAClearError(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	id := uuid.MustParse(groupEntitlementTestID)
	env.mems.EXPECT().AddGroupEntitlement(gomock.Any(), gomock.Any()).Return(
		groupEntitlementOKResult(&memberentitlementmanagement.GroupEntitlement{Id: &id}), nil,
	)
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).
		Return(&memberentitlementmanagement.GroupEntitlement{Id: &id}, nil).MinTimes(1)

	resp := &resource.CreateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
	env.res.Create(context.Background(), resource.CreateRequest{Plan: groupEntitlementTestPlan(t, groupEntitlementPlannedCreate())}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics[0].Detail(), "did not reflect the written values")
}

func TestGroupEntitlementCreate_StopsWhenTheContextIsCancelled(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	groupEntitlementPollTimeout = time.Minute
	id := uuid.MustParse(groupEntitlementTestID)
	env.mems.EXPECT().AddGroupEntitlement(gomock.Any(), gomock.Any()).Return(
		groupEntitlementOKResult(&memberentitlementmanagement.GroupEntitlement{Id: &id}), nil,
	)
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).
		Return(&memberentitlementmanagement.GroupEntitlement{Id: &id}, nil).AnyTimes()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp := &resource.CreateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
	env.res.Create(ctx, resource.CreateRequest{Plan: groupEntitlementTestPlan(t, groupEntitlementPlannedCreate())}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics[0].Detail(), "context canceled")
}

// Defect 091: an empty or missing Results array is an error, never a panic.
func TestGroupEntitlementCreate_EmptyResultsIsAnErrorNotAPanic(t *testing.T) {
	empty := []memberentitlementmanagement.GroupOperationResult{}
	for name, ref := range map[string]*memberentitlementmanagement.GroupEntitlementOperationReference{
		"nil reference": nil,
		"nil results":   {},
		"empty results": {Results: &empty},
	} {
		env := groupEntitlementNewTestEnv(t)
		env.mems.EXPECT().AddGroupEntitlement(gomock.Any(), gomock.Any()).Return(ref, nil)
		resp := &resource.CreateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
		require.NotPanics(t, func() {
			env.res.Create(context.Background(), resource.CreateRequest{Plan: groupEntitlementTestPlan(t, groupEntitlementPlannedCreate())}, resp)
		}, name)
		require.True(t, resp.Diagnostics.HasError(), name)
		require.Contains(t, resp.Diagnostics[0].Detail(), "no operation result", name)
	}
}

func TestGroupEntitlementCreate_ReportsAFailedOperation(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	failed := false
	key, msg := interface{}("VS403283"), interface{}("group already exists")
	env.mems.EXPECT().AddGroupEntitlement(gomock.Any(), gomock.Any()).Return(&memberentitlementmanagement.GroupEntitlementOperationReference{
		Results: &[]memberentitlementmanagement.GroupOperationResult{{IsSuccess: &failed, Errors: &[]azuredevops.KeyValuePair{{Key: &key, Value: &msg}}}},
	}, nil)
	resp := &resource.CreateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
	env.res.Create(context.Background(), resource.CreateRequest{Plan: groupEntitlementTestPlan(t, groupEntitlementPlannedCreate())}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics[0].Detail(), "group already exists")
}

func groupEntitlementCurrentState(t *testing.T) groupEntitlementModel {
	t.Helper()
	m := groupEntitlementImportModel(groupEntitlementTestID)
	require.False(t, flattenGroupEntitlementFramework(&m, groupEntitlementTestEntitlement(t)).HasError())
	return m
}

func TestGroupEntitlementUpdate_PatchesLicenseRuleAndSurvivesAStaleRead(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	state := groupEntitlementCurrentState(t)
	plan := state
	plan.AccountLicenseType = types.StringValue("stakeholder")
	plan.MsdnLicenseType = types.StringUnknown()
	plan.LicenseDisplayName = types.StringUnknown()
	plan.RuleOption = types.StringValue("applyGroupRule")

	var sent memberentitlementmanagement.UpdateGroupEntitlementArgs
	env.mems.EXPECT().UpdateGroupEntitlement(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a memberentitlementmanagement.UpdateGroupEntitlementArgs) (*memberentitlementmanagement.GroupEntitlementOperationReference, error) {
			sent = a
			return groupEntitlementOKResult(nil), nil // the response carries no entitlement: the read must be polled
		},
	)

	updated := groupEntitlementTestEntitlement(t)
	stakeholder := licensing.AccountLicenseTypeValues.Stakeholder
	updated.LicenseRule.AccountLicenseType = &stakeholder
	gomock.InOrder(
		env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(groupEntitlementTestEntitlement(t), nil), // stale: still express
		env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(updated, nil),
	)

	resp := &resource.UpdateResponse{State: groupEntitlementTestState(t, state)}
	env.res.Update(context.Background(), resource.UpdateRequest{Plan: groupEntitlementTestPlan(t, plan), State: groupEntitlementTestState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, groupEntitlementTestID, sent.GroupId.String())
	require.Equal(t, licensingrule.RuleOptionValues.ApplyGroupRule, *sent.RuleOption)
	ops := *sent.Document
	require.Len(t, ops, 1)
	require.Equal(t, "/licenseRule", *ops[0].Path)

	var got groupEntitlementModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, "stakeholder", got.AccountLicenseType.ValueString())
}

func TestGroupEntitlementUpdate_EmptyResultsIsAnErrorNotAPanic(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	state := groupEntitlementCurrentState(t)
	plan := state
	plan.AccountLicenseType = types.StringValue("stakeholder")
	plan.MsdnLicenseType = types.StringUnknown()
	env.mems.EXPECT().UpdateGroupEntitlement(gomock.Any(), gomock.Any()).Return(&memberentitlementmanagement.GroupEntitlementOperationReference{}, nil)

	resp := &resource.UpdateResponse{State: groupEntitlementTestState(t, state)}
	require.NotPanics(t, func() {
		env.res.Update(context.Background(), resource.UpdateRequest{Plan: groupEntitlementTestPlan(t, plan), State: groupEntitlementTestState(t, state)}, resp)
	})
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics[0].Detail(), "no operation result")
}

func TestGroupEntitlementUpdate_NothingStoredChangedSendsNoPatch(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	state := groupEntitlementCurrentState(t)
	plan := state
	plan.MsdnLicenseType = types.StringUnknown()
	plan.RuleOption = types.StringValue("testApplyGroupRule")
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(groupEntitlementTestEntitlement(t), nil)

	resp := &resource.UpdateResponse{State: groupEntitlementTestState(t, state)}
	env.res.Update(context.Background(), resource.UpdateRequest{Plan: groupEntitlementTestPlan(t, plan), State: groupEntitlementTestState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupEntitlementModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, "testApplyGroupRule", got.RuleOption.ValueString())
}

func TestGroupEntitlementDelete_SendsOptionsAndRemovesTheGroup(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	state := groupEntitlementCurrentState(t)
	state.RemoveGroupMembership = types.BoolValue(true)
	state.RuleOption = types.StringValue("testApplyGroupRule")

	env.mems.EXPECT().DeleteGroupEntitlement(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a memberentitlementmanagement.DeleteGroupEntitlementArgs) (*memberentitlementmanagement.GroupEntitlementOperationReference, error) {
			require.True(t, *a.RemoveGroupMembership)
			require.Equal(t, licensingrule.RuleOptionValues.TestApplyGroupRule, *a.RuleOption)
			return groupEntitlementOKResult(nil), nil
		},
	)
	env.graph.EXPECT().DeleteGroup(gomock.Any(), graph.DeleteGroupArgs{GroupDescriptor: groupEntitlementTestStrPtr("vssgp.AAAA")}).Return(nil)

	resp := &resource.DeleteResponse{}
	env.res.Delete(context.Background(), resource.DeleteRequest{State: groupEntitlementTestState(t, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// Item 179: a delete the service reports as failed is an error and the state is kept.
func TestGroupEntitlementDelete_FailedOperationIsAnError(t *testing.T) {
	failed := false
	key, msg := interface{}("VS1"), interface{}("rule could not be removed")
	cases := map[string]*memberentitlementmanagement.GroupEntitlementOperationReference{
		"haveResultsSucceeded false": {HaveResultsSucceeded: &failed},
		"result not successful": {Results: &[]memberentitlementmanagement.GroupOperationResult{
			{IsSuccess: &failed, Errors: &[]azuredevops.KeyValuePair{{Key: &key, Value: &msg}}},
		}},
	}
	for name, ref := range cases {
		env := groupEntitlementNewTestEnv(t)
		env.mems.EXPECT().DeleteGroupEntitlement(gomock.Any(), gomock.Any()).Return(ref, nil)
		// no GraphClient.DeleteGroup expectation: the local group must stay when the entitlement delete failed.
		resp := &resource.DeleteResponse{}
		env.res.Delete(context.Background(), resource.DeleteRequest{State: groupEntitlementTestState(t, groupEntitlementCurrentState(t))}, resp)
		require.True(t, resp.Diagnostics.HasError(), name)
	}
}

func TestGroupEntitlementDelete_NoOptionsLeavesThemUnset(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	env.mems.EXPECT().DeleteGroupEntitlement(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a memberentitlementmanagement.DeleteGroupEntitlementArgs) (*memberentitlementmanagement.GroupEntitlementOperationReference, error) {
			require.Nil(t, a.RemoveGroupMembership)
			require.Nil(t, a.RuleOption)
			return nil, nil
		},
	)
	env.graph.EXPECT().DeleteGroup(gomock.Any(), gomock.Any()).Return(nil)
	resp := &resource.DeleteResponse{}
	env.res.Delete(context.Background(), resource.DeleteRequest{State: groupEntitlementTestState(t, groupEntitlementCurrentState(t))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// Item 183: importing an id that does not exist is an error, not an empty state.
func TestGroupEntitlementImport_MissingObjectIsAnError(t *testing.T) {
	deleted := true
	for name, answer := range map[string]func() (*memberentitlementmanagement.GroupEntitlement, error){
		"404": func() (*memberentitlementmanagement.GroupEntitlement, error) {
			return nil, azuredevops.WrappedError{StatusCode: groupEntitlementTestIntPtr(http.StatusNotFound)}
		},
		"no entitlement": func() (*memberentitlementmanagement.GroupEntitlement, error) {
			return &memberentitlementmanagement.GroupEntitlement{}, nil
		},
		"deleted group": func() (*memberentitlementmanagement.GroupEntitlement, error) {
			ge := groupEntitlementTestEntitlement(t)
			ge.Group.IsDeleted = &deleted
			return ge, nil
		},
	} {
		env := groupEntitlementNewTestEnv(t)
		env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).DoAndReturn(
			func(context.Context, memberentitlementmanagement.GetGroupEntitlementArgs) (*memberentitlementmanagement.GroupEntitlement, error) {
				return answer()
			},
		)
		resp := &resource.ImportStateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
		env.res.ImportState(context.Background(), resource.ImportStateRequest{ID: groupEntitlementTestID}, resp)
		require.True(t, resp.Diagnostics.HasError(), name)
		require.Equal(t, "Cannot import non-existent remote object", resp.Diagnostics[0].Summary(), name)
	}
}

func TestGroupEntitlementImport_ReadsAnExistingGroup(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(groupEntitlementTestEntitlement(t), nil)
	resp := &resource.ImportStateResponse{State: groupEntitlementTestState(t, groupEntitlementImportModel(""))}
	env.res.ImportState(context.Background(), resource.ImportStateRequest{ID: groupEntitlementTestID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got groupEntitlementModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, "express", got.AccountLicenseType.ValueString())
	require.True(t, got.RuleOption.IsNull())
}

func TestGroupEntitlementRead_NotFoundRemovesTheResource(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: groupEntitlementTestIntPtr(http.StatusNotFound)})
	resp := &resource.ReadResponse{State: groupEntitlementTestState(t, groupEntitlementCurrentState(t))}
	env.res.Read(context.Background(), resource.ReadRequest{State: groupEntitlementTestState(t, groupEntitlementCurrentState(t))}, resp)
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull())
}

func TestGroupEntitlementRead_OtherErrorsAreReturned(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := &resource.ReadResponse{State: groupEntitlementTestState(t, groupEntitlementCurrentState(t))}
	env.res.Read(context.Background(), resource.ReadRequest{State: groupEntitlementTestState(t, groupEntitlementCurrentState(t))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "an error other than 404 must not drop the state")
}

func groupEntitlementTestDataSource(t *testing.T, env groupEntitlementTestEnv) (*groupEntitlementDataSource, datasource.SchemaResponse) {
	t.Helper()
	ds := &groupEntitlementDataSource{client: env.res.client}
	var sr datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError())
	return ds, sr
}

func groupEntitlementDataConfig(t *testing.T, sr datasource.SchemaResponse, id string) tfsdk.Config {
	t.Helper()
	typ := sr.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	vals["id"] = tftypes.NewValue(tftypes.String, id)
	return tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(typ, vals)}
}

func TestGroupEntitlementDataSource_ReadsByID(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	ds, sr := groupEntitlementTestDataSource(t, env)
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a memberentitlementmanagement.GetGroupEntitlementArgs) (*memberentitlementmanagement.GroupEntitlement, error) {
			require.Equal(t, groupEntitlementTestID, a.GroupId.String())
			return groupEntitlementTestEntitlement(t), nil
		},
	)

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: groupEntitlementDataConfig(t, sr, groupEntitlementTestID)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got groupEntitlementDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, "ops", got.DisplayName.ValueString())
	require.Equal(t, "express", got.AccountLicenseType.ValueString())
	require.Equal(t, "Basic", got.LicenseDisplayName.ValueString())
	require.Equal(t, "applied", got.Status.ValueString())
	require.Equal(t, "vssgp.AAAA", got.Descriptor.ValueString())
	projects, err := groupEntitlementProjectModels(context.Background(), got.ProjectEntitlements)
	require.NoError(t, err)
	require.Len(t, projects, 1)
}

func TestGroupEntitlementDataSource_ErrorsAreSurfaced(t *testing.T) {
	env := groupEntitlementNewTestEnv(t)
	ds, sr := groupEntitlementTestDataSource(t, env)
	env.mems.EXPECT().GetGroupEntitlement(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: groupEntitlementTestIntPtr(http.StatusNotFound)})
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: groupEntitlementDataConfig(t, sr, groupEntitlementTestID)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Group entitlement not found", resp.Diagnostics[0].Summary())

	resp = &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: groupEntitlementDataConfig(t, sr, "not-a-uuid")}, resp)
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Invalid group entitlement ID", resp.Diagnostics[0].Summary())
}

func groupEntitlementTestIntPtr(i int) *int       { return &i }
func groupEntitlementTestStrPtr(s string) *string { return &s }
