//go:build all || data_pipeline_approvals || pipelinesapproval

package pipelinesapproval_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	plpkg "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/pipelinesapproval"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const pipelineApprovalsReadProject = "Fabrikam"

func pipelineApprovalsReadSetup(t *testing.T) (datasource.DataSource, *azdosdkmocks.MockPipelinesapprovalClient, dsschema.Schema) {
	t.Helper()
	mock := azdosdkmocks.NewMockPipelinesapprovalClient(gomock.NewController(t))
	d := plpkg.NewPipelineApprovalsDataSource()
	cfg := &datasource.ConfigureResponse{}
	d.(datasource.DataSourceWithConfigure).Configure(context.Background(),
		datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{PipelinesApprovalClient: mock, Ctx: context.Background()}}, cfg)
	require.False(t, cfg.Diagnostics.HasError())
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return d, mock, resp.Schema
}

// pipelineApprovalsReadConfig builds a configuration that sets only the given attributes.
func pipelineApprovalsReadConfig(t *testing.T, s dsschema.Schema, values map[string]any) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	for name, v := range values {
		switch x := v.(type) {
		case string:
			require.False(t, state.SetAttribute(ctx, path.Root(name), types.StringValue(x)).HasError())
		case int64:
			require.False(t, state.SetAttribute(ctx, path.Root(name), types.Int64Value(x)).HasError())
		case []string:
			set, diags := types.SetValueFrom(ctx, types.StringType, x)
			require.False(t, diags.HasError())
			require.False(t, state.SetAttribute(ctx, path.Root(name), set).HasError())
		default:
			t.Fatalf("unsupported config value %T", v)
		}
	}
	return tfsdk.Config{Schema: s, Raw: state.Raw}
}

// pipelineApprovalsStateAttr reads one attribute of the state at a path.
func pipelineApprovalsStateAttr[T attr.Value](t *testing.T, resp *datasource.ReadResponse, p path.Path, into T) T {
	t.Helper()
	diags := resp.State.GetAttribute(context.Background(), p, &into)
	require.False(t, diags.HasError(), "%v", diags)
	return into
}

func pipelineApprovalsStateListLen(t *testing.T, resp *datasource.ReadResponse, p path.Path) int {
	t.Helper()
	var l types.List
	require.False(t, resp.State.GetAttribute(context.Background(), p, &l).HasError())
	require.False(t, l.IsNull(), "list at %s is null", p)
	return len(l.Elements())
}

func pipelineApprovalsStr(t *testing.T, resp *datasource.ReadResponse, p path.Path) types.String {
	t.Helper()
	return pipelineApprovalsStateAttr(t, resp, p, types.String{})
}

func pipelineApprovalsRead(t *testing.T, d datasource.DataSource, s dsschema.Schema, cfg tfsdk.Config) *datasource.ReadResponse {
	t.Helper()
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func pipelineApprovalsReadIdentity(id, name string) *webapi.IdentityRef {
	return &webapi.IdentityRef{
		Id:          &id,
		DisplayName: &name,
		UniqueName:  strPtr(name + "@example.com"),
		Descriptor:  strPtr("aad." + id),
	}
}

func strPtr(s string) *string { return &s }

func pipelineApprovalsReadApproval(id uuid.UUID, runID int, status adoApproval.ApprovalStatus) adoApproval.Approval {
	created := azuredevops.Time{Time: time.Date(2026, 12, 7, 9, 9, 28, 993000000, time.UTC)}
	order := adoApproval.ApprovalExecutionOrderValues.AnyOrder
	minApprovers := 1
	runName := "20261207.4"
	return adoApproval.Approval{
		Id:                   &id,
		Status:               &status,
		CreatedOn:            &created,
		LastModifiedOn:       &created,
		ExecutionOrder:       &order,
		MinRequiredApprovers: &minApprovers,
		BlockedApprovers:     &[]webapi.IdentityRef{*pipelineApprovalsReadIdentity("b1", "Blocked One")},
		Pipeline: &adoApproval.PipelineReference{
			Id:    strPtr("1952"),
			Name:  strPtr("Contoso Web"),
			Owner: &adoApproval.PipelineOwnerReference{Id: &runID, Name: &runName},
		},
	}
}

func pipelineApprovalsReadStep() adoApproval.ApprovalStep {
	at := azuredevops.Time{Time: time.Date(2026, 12, 7, 9, 9, 33, 627000000, time.UTC)}
	order := 1
	status := adoApproval.ApprovalStatusValues.Approved
	perms := adoApproval.ApprovalPermissionsValues.View
	return adoApproval.ApprovalStep{
		ActualApprover:   pipelineApprovalsReadIdentity("u1", "Alice"),
		AssignedApprover: pipelineApprovalsReadIdentity("u2", "Bob"),
		Comment:          strPtr("ship it"),
		DeferredTo:       &at,
		InitiatedOn:      &at,
		LastModifiedBy:   pipelineApprovalsReadIdentity("u1", "Alice"),
		LastModifiedOn:   &at,
		Order:            &order,
		Permissions:      &perms,
		Status:           &status,
		History: &[]adoApproval.ApprovalStepHistory{{
			AssignedTo: pipelineApprovalsReadIdentity("u3", "Carol"),
			Comment:    strPtr("handover"),
			CreatedBy:  pipelineApprovalsReadIdentity("u2", "Bob"),
			CreatedOn:  &at,
		}},
	}
}

func TestPipelineApprovalsDataSource_Read_FlattensEveryField(t *testing.T) {
	d, mock, s := pipelineApprovalsReadSetup(t)
	id := uuid.New()
	a := pipelineApprovalsReadApproval(id, 265, adoApproval.ApprovalStatusValues.Approved)
	a.Steps = &[]adoApproval.ApprovalStep{pipelineApprovalsReadStep()}
	perms := adoApproval.ApprovalPermissionsValues.View
	a.Permissions = &perms
	mock.EXPECT().QueryApprovals(gomock.Any(), gomock.Any()).Return(&[]adoApproval.Approval{a}, nil)

	resp := pipelineApprovalsRead(t, d, s, pipelineApprovalsReadConfig(t, s, map[string]any{"project_id": pipelineApprovalsReadProject}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	str := func(expr path.Path) string { return pipelineApprovalsStr(t, resp, expr).ValueString() }
	ap := path.Root("approvals").AtListIndex(0)
	step := ap.AtName("steps").AtListIndex(0)
	hist := step.AtName("history").AtListIndex(0)
	const wantStepTime = "2026-12-07T09:09:33.627Z"

	assert.Equal(t, pipelineApprovalsReadProject, str(path.Root("id")))
	require.Equal(t, 1, pipelineApprovalsStateListLen(t, resp, path.Root("approvals")))
	assert.Equal(t, id.String(), str(ap.AtName("id")))
	assert.Equal(t, "approved", str(ap.AtName("status")))
	assert.Equal(t, "ship it", str(ap.AtName("comment")), "the approval's comment is the comment of its step")
	assert.True(t, pipelineApprovalsStr(t, resp, ap.AtName("instructions")).IsNull())
	assert.Equal(t, "u1", str(ap.AtName("approved_by_id")))
	assert.Equal(t, "2026-12-07T09:09:28.993Z", str(ap.AtName("created_on")))
	assert.Equal(t, "2026-12-07T09:09:28.993Z", str(ap.AtName("last_modified_on")))
	assert.Equal(t, "anyOrder", str(ap.AtName("execution_order")))
	var minApprovers types.Int64
	require.False(t, resp.State.GetAttribute(context.Background(), ap.AtName("min_required_approvers"), &minApprovers).HasError())
	assert.Equal(t, int64(1), minApprovers.ValueInt64())
	assert.Equal(t, "view", str(ap.AtName("permissions")))

	require.Equal(t, 1, pipelineApprovalsStateListLen(t, resp, ap.AtName("blocked_approvers")))
	blocked := ap.AtName("blocked_approvers").AtListIndex(0)
	assert.Equal(t, "b1", str(blocked.AtName("id")))
	assert.Equal(t, "Blocked One", str(blocked.AtName("display_name")))
	assert.Equal(t, "Blocked One@example.com", str(blocked.AtName("unique_name")))
	assert.Equal(t, "aad.b1", str(blocked.AtName("descriptor")))

	assert.Equal(t, "1952", str(ap.AtName("pipeline").AtName("id")))
	assert.Equal(t, "Contoso Web", str(ap.AtName("pipeline").AtName("name")))
	assert.Equal(t, "265", str(ap.AtName("pipeline").AtName("run_id")))
	assert.Equal(t, "20261207.4", str(ap.AtName("pipeline").AtName("run_name")))

	require.Equal(t, 1, pipelineApprovalsStateListLen(t, resp, ap.AtName("steps")))
	assert.Equal(t, "u1", str(step.AtName("actual_approver").AtName("id")))
	assert.Equal(t, "Bob", str(step.AtName("assigned_approver").AtName("display_name")))
	assert.Equal(t, "ship it", str(step.AtName("comment")))
	assert.Equal(t, wantStepTime, str(step.AtName("deferred_to")))
	assert.Equal(t, wantStepTime, str(step.AtName("initiated_on")))
	assert.Equal(t, "u1", str(step.AtName("last_modified_by").AtName("id")))
	assert.Equal(t, wantStepTime, str(step.AtName("last_modified_on")))
	var order types.Int64
	require.False(t, resp.State.GetAttribute(context.Background(), step.AtName("order"), &order).HasError())
	assert.Equal(t, int64(1), order.ValueInt64())
	assert.Equal(t, "view", str(step.AtName("permissions")))
	assert.Equal(t, "approved", str(step.AtName("status")))

	require.Equal(t, 1, pipelineApprovalsStateListLen(t, resp, step.AtName("history")))
	assert.Equal(t, "u3", str(hist.AtName("assigned_to").AtName("id")))
	assert.Equal(t, "handover", str(hist.AtName("comment")))
	assert.Equal(t, "u2", str(hist.AtName("created_by").AtName("id")))
	assert.Equal(t, wantStepTime, str(hist.AtName("created_on")))
}

func TestPipelineApprovalsDataSource_Read_NobodyHasActedIsNullNotEmpty(t *testing.T) {
	d, mock, s := pipelineApprovalsReadSetup(t)
	a := pipelineApprovalsReadApproval(uuid.New(), 7, adoApproval.ApprovalStatusValues.Pending)
	pending := adoApproval.ApprovalStatusValues.Pending
	a.Steps = &[]adoApproval.ApprovalStep{{AssignedApprover: pipelineApprovalsReadIdentity("u2", "Bob"), Status: &pending}}
	mock.EXPECT().QueryApprovals(gomock.Any(), gomock.Any()).Return(&[]adoApproval.Approval{a}, nil)

	resp := pipelineApprovalsRead(t, d, s, pipelineApprovalsReadConfig(t, s, map[string]any{"project_id": pipelineApprovalsReadProject}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	ap := path.Root("approvals").AtListIndex(0)
	assert.True(t, pipelineApprovalsStr(t, resp, ap.AtName("approved_by_id")).IsNull(), "approved_by_id must be null, not an empty string")
	assert.True(t, pipelineApprovalsStr(t, resp, ap.AtName("comment")).IsNull(), "comment must be null, not an empty string")
	assert.True(t, pipelineApprovalsStr(t, resp, ap.AtName("permissions")).IsNull())
	var actual types.Object
	require.False(t, resp.State.GetAttribute(context.Background(), ap.AtName("steps").AtListIndex(0).AtName("actual_approver"), &actual).HasError())
	assert.True(t, actual.IsNull(), "an absent actual approver is a null object")
}

func TestPipelineApprovalsDataSource_Read_PassesFiltersToTheService(t *testing.T) {
	d, mock, s := pipelineApprovalsReadSetup(t)
	idA, idB := uuid.New(), uuid.New()
	mock.EXPECT().QueryApprovals(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a adoApproval.QueryApprovalsArgs) (*[]adoApproval.Approval, error) {
			assert.Equal(t, pipelineApprovalsReadProject, *a.Project)
			require.NotNil(t, a.ApprovalIds)
			assert.ElementsMatch(t, []uuid.UUID{idA, idB}, *a.ApprovalIds)
			require.NotNil(t, a.AssignedTo)
			assert.Equal(t, []string{"a@example.com", "b@example.com"}, *a.AssignedTo, "assignees are sent in a stable order")
			require.NotNil(t, a.State)
			assert.Equal(t, adoApproval.ApprovalStatusValues.Pending, *a.State)
			require.NotNil(t, a.Top)
			assert.Equal(t, 5, *a.Top)
			require.NotNil(t, a.Expand)
			assert.Equal(t, adoApproval.ApprovalDetailsExpandParameter("steps,permissions"), *a.Expand)
			return &[]adoApproval.Approval{}, nil
		},
	)

	resp := pipelineApprovalsRead(t, d, s, pipelineApprovalsReadConfig(t, s, map[string]any{
		"project_id":   pipelineApprovalsReadProject,
		"approval_ids": []string{idA.String(), idB.String()},
		"assigned_to":  []string{"b@example.com", "a@example.com"},
		"state":        "pending",
		"top":          int64(5),
		"expand":       "steps,permissions",
	}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestPipelineApprovalsDataSource_Read_DefaultsToExpandingSteps(t *testing.T) {
	d, mock, s := pipelineApprovalsReadSetup(t)
	mock.EXPECT().QueryApprovals(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a adoApproval.QueryApprovalsArgs) (*[]adoApproval.Approval, error) {
			require.NotNil(t, a.Expand)
			assert.Equal(t, adoApproval.ApprovalDetailsExpandParameterValues.Steps, *a.Expand)
			assert.Nil(t, a.ApprovalIds)
			assert.Nil(t, a.AssignedTo)
			assert.Nil(t, a.State)
			assert.Nil(t, a.Top)
			return nil, nil
		},
	)

	resp := pipelineApprovalsRead(t, d, s, pipelineApprovalsReadConfig(t, s, map[string]any{"project_id": pipelineApprovalsReadProject}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, pipelineApprovalsReadProject, pipelineApprovalsStr(t, resp, path.Root("id")).ValueString())
	assert.Equal(t, 0, pipelineApprovalsStateListLen(t, resp, path.Root("approvals")), "no approvals is an empty list, not null")
}

// The service ignores a runId query parameter (it returns every approval of the project), so the run filter
// is applied to the result, by the run that owns each approval, and the cap applies after it.
func TestPipelineApprovalsDataSource_Read_FiltersByRunAfterTheQuery(t *testing.T) {
	d, mock, s := pipelineApprovalsReadSetup(t)
	pending := adoApproval.ApprovalStatusValues.Pending
	mine1 := pipelineApprovalsReadApproval(uuid.New(), 265, pending)
	other := pipelineApprovalsReadApproval(uuid.New(), 266, pending)
	noPipeline := pipelineApprovalsReadApproval(uuid.New(), 265, pending)
	noPipeline.Pipeline = nil
	mine2 := pipelineApprovalsReadApproval(uuid.New(), 265, pending)
	mock.EXPECT().QueryApprovals(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a adoApproval.QueryApprovalsArgs) (*[]adoApproval.Approval, error) {
			assert.Nil(t, a.Top, "the cap is applied after the run filter, so it is not sent to the service")
			return &[]adoApproval.Approval{other, noPipeline, mine1, mine2}, nil
		},
	).Times(2)

	read := func(extra map[string]any) []string {
		values := map[string]any{"project_id": pipelineApprovalsReadProject, "pipeline_run_id": "265"}
		for k, v := range extra {
			values[k] = v
		}
		resp := pipelineApprovalsRead(t, d, s, pipelineApprovalsReadConfig(t, s, values))
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, pipelineApprovalsReadProject+"/265", pipelineApprovalsStr(t, resp, path.Root("id")).ValueString())
		n := pipelineApprovalsStateListLen(t, resp, path.Root("approvals"))
		ids := make([]string, 0, n)
		for i := 0; i < n; i++ {
			ids = append(ids, pipelineApprovalsStr(t, resp, path.Root("approvals").AtListIndex(i).AtName("id")).ValueString())
		}
		return ids
	}

	assert.Equal(t, []string{mine1.Id.String(), mine2.Id.String()}, read(nil))
	assert.Equal(t, []string{mine1.Id.String()}, read(map[string]any{"top": int64(1)}))
}

func TestPipelineApprovalsDataSource_Read_ErrorsAreReturned(t *testing.T) {
	d, mock, s := pipelineApprovalsReadSetup(t)
	mock.EXPECT().QueryApprovals(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := pipelineApprovalsRead(t, d, s, pipelineApprovalsReadConfig(t, s, map[string]any{"project_id": pipelineApprovalsReadProject}))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestPipelineApprovalsDataSource_Schema_Filters(t *testing.T) {
	_, _, s := pipelineApprovalsReadSetup(t)
	for _, name := range []string{"pipeline_run_id", "approval_ids", "assigned_to", "state", "top", "expand"} {
		a, ok := s.Attributes[name]
		require.Truef(t, ok, "%s must be an attribute", name)
		assert.Truef(t, a.IsOptional(), "%s must be optional", name)
		assert.Falsef(t, a.IsComputed(), "%s must not be computed", name)
	}
	nested := s.Attributes["approvals"].(dsschema.ListNestedAttribute).NestedObject.Attributes
	for _, name := range []string{
		"created_on", "last_modified_on", "execution_order", "min_required_approvers", "blocked_approvers",
		"permissions", "pipeline", "steps",
	} {
		a, ok := nested[name]
		require.Truef(t, ok, "approvals.%s must exist", name)
		assert.Truef(t, a.IsComputed(), "approvals.%s must be computed", name)
	}
	steps := nested["steps"].(dsschema.ListNestedAttribute).NestedObject.Attributes
	for _, name := range []string{
		"actual_approver", "assigned_approver", "comment", "deferred_to", "history", "initiated_on",
		"last_modified_by", "last_modified_on", "order", "permissions", "status",
	} {
		a, ok := steps[name]
		require.Truef(t, ok, "approvals.steps.%s must exist", name)
		assert.Truef(t, a.IsComputed(), "approvals.steps.%s must be computed", name)
	}
	history := steps["history"].(dsschema.ListNestedAttribute).NestedObject.Attributes
	for _, name := range []string{"assigned_to", "comment", "created_by", "created_on"} {
		_, ok := history[name]
		assert.Truef(t, ok, "approvals.steps.history.%s must exist", name)
	}
}

func pipelineApprovalsValidateString(t *testing.T, s dsschema.Schema, attr, value string) bool {
	t.Helper()
	a := s.Attributes[attr].(dsschema.StringAttribute)
	var failed bool
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attr), ConfigValue: types.StringValue(value)}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return !failed
}

func TestPipelineApprovalsDataSource_Validators(t *testing.T) {
	_, _, s := pipelineApprovalsReadSetup(t)

	for _, ok := range []string{"1", "265", "9007199254"} {
		assert.Truef(t, pipelineApprovalsValidateString(t, s, "pipeline_run_id", ok), "run id %q must be accepted", ok)
	}
	for _, bad := range []string{"", "0", "-1", "007", "abc", "1.5", "12 "} {
		assert.Falsef(t, pipelineApprovalsValidateString(t, s, "pipeline_run_id", bad), "run id %q must be rejected", bad)
	}
	for _, ok := range []string{"pending", "approved", "rejected", "canceled", "timedOut", "deferred", "all"} {
		assert.Truef(t, pipelineApprovalsValidateString(t, s, "state", ok), "state %q must be accepted", ok)
	}
	for _, bad := range []string{"", "Pending", "pending,approved", "done"} {
		assert.Falsef(t, pipelineApprovalsValidateString(t, s, "state", bad), "state %q must be rejected", bad)
	}
	for _, ok := range []string{"none", "steps", "permissions", "steps,permissions", "permissions,steps"} {
		assert.Truef(t, pipelineApprovalsValidateString(t, s, "expand", ok), "expand %q must be accepted", ok)
	}
	for _, bad := range []string{"", "all", "steps,", "steps, permissions", "steps,steps"} {
		assert.Falsef(t, pipelineApprovalsValidateString(t, s, "expand", bad), "expand %q must be rejected", bad)
	}

	top := s.Attributes["top"].(dsschema.Int64Attribute)
	for value, wantOK := range map[int64]bool{1: true, 100: true, 0: false, -3: false} {
		failed := false
		for _, v := range top.Validators {
			resp := &validator.Int64Response{}
			v.ValidateInt64(context.Background(), validator.Int64Request{Path: path.Root("top"), ConfigValue: types.Int64Value(value)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		assert.Equalf(t, wantOK, !failed, "top %d", value)
	}

	ids := s.Attributes["approval_ids"].(dsschema.SetAttribute)
	for _, tc := range []struct {
		values []string
		ok     bool
	}{
		{[]string{uuid.NewString()}, true},
		{[]string{uuid.NewString(), uuid.NewString()}, true},
		{[]string{"not-a-uuid"}, false},
		{[]string{uuid.NewString(), ""}, false},
		{[]string{}, false},
	} {
		set, diags := types.SetValueFrom(context.Background(), types.StringType, tc.values)
		require.False(t, diags.HasError())
		failed := false
		for _, v := range ids.Validators {
			resp := &validator.SetResponse{}
			v.ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("approval_ids"), ConfigValue: set}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		assert.Equalf(t, tc.ok, !failed, "approval_ids %v", tc.values)
	}
}
