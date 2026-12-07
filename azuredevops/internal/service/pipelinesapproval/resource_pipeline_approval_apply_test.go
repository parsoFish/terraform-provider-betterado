//go:build all || pipelinesapproval

package pipelinesapproval

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	pipelineApprovalTestProject  = "11111111-1111-1111-1111-111111111111"
	pipelineApprovalTestApproval = "22222222-2222-2222-2222-222222222222"
	pipelineApprovalTestGroup    = "33333333-3333-3333-3333-333333333333"
)

func pipelineApprovalTestResource(t *testing.T) (*PipelineApprovalResource, *azdosdkmocks.MockPipelinesapprovalClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockPipelinesapprovalClient(ctrl)
	return &PipelineApprovalResource{client: &client.AggregatedClient{PipelinesApprovalClient: mock, Ctx: context.Background()}}, mock
}

func pipelineApprovalFastSettle(t *testing.T) {
	t.Helper()
	timeout, interval := pipelineApprovalSettleTimeout, pipelineApprovalSettleInterval
	pipelineApprovalSettleTimeout, pipelineApprovalSettleInterval = 100*time.Millisecond, time.Millisecond
	t.Cleanup(func() { pipelineApprovalSettleTimeout, pipelineApprovalSettleInterval = timeout, interval })
}

func pipelineApprovalTestSchema(t *testing.T) tfsdk.Plan {
	t.Helper()
	var resp resource.SchemaResponse
	NewPipelineApprovalResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return tfsdk.Plan{Schema: resp.Schema, Raw: tftypes.NewValue(resp.Schema.Type().TerraformType(context.Background()), nil)}
}

// pipelineApprovalUnknownComputed returns a model whose server-reported attributes are unknown,
// as the plan of a create is.
func pipelineApprovalUnknownComputed(m pipelineApprovalModel) pipelineApprovalModel {
	m.ID = types.StringUnknown()
	m.Comment = types.StringUnknown()
	m.CreatedOn = types.StringUnknown()
	m.LastModifiedOn = types.StringUnknown()
	m.ExecutionOrder = types.StringUnknown()
	m.MinRequiredApprovers = types.Int64Unknown()
	m.Instructions = types.StringUnknown()
	m.Permissions = types.StringUnknown()
	m.BlockedApprovers = types.ListUnknown(types.ObjectType{AttrTypes: pipelineApprovalIdentityAttrTypes})
	m.Pipeline = types.ObjectUnknown(pipelineApprovalPipelineAttrTypes)
	m.Steps = types.ListUnknown(types.ObjectType{AttrTypes: pipelineApprovalStepAttrTypes})
	return m
}

func pipelineApprovalPlanOf(t *testing.T, m pipelineApprovalModel) tfsdk.Plan {
	t.Helper()
	plan := pipelineApprovalTestSchema(t)
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func pipelineApprovalStateOf(t *testing.T, m pipelineApprovalModel) tfsdk.State {
	t.Helper()
	p := pipelineApprovalPlanOf(t, m)
	return tfsdk.State{Schema: p.Schema, Raw: p.Raw}
}

func pipelineApprovalEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	p := pipelineApprovalTestSchema(t)
	return tfsdk.State{Schema: p.Schema, Raw: p.Raw}
}

func pipelineApprovalCreatePlan(status string, comment types.String) pipelineApprovalModel {
	m := pipelineApprovalUnknownComputedKeepingConfig(pipelineApprovalModel{
		ProjectID:        types.StringValue(pipelineApprovalTestProject),
		ApprovalID:       types.StringValue(pipelineApprovalTestApproval),
		Status:           types.StringValue(status),
		Comment:          comment,
		DeferredTo:       types.StringNull(),
		ReassignTo:       types.StringNull(),
		AssignedApprover: types.StringNull(),
	})
	return m
}

func pipelineApprovalStr(s string) *string { return &s }

func pipelineApprovalIdentityOf(id string) *webapi.IdentityRef {
	return &webapi.IdentityRef{Id: &id, DisplayName: pipelineApprovalStr("Contoso " + id[:4]), UniqueName: pipelineApprovalStr(id + "@contoso.example")}
}

func pipelineApprovalServed(overall adoApproval.ApprovalStatus, stepStatus adoApproval.ApprovalStatus, comment string) *adoApproval.Approval {
	id := uuid.MustParse(pipelineApprovalTestApproval)
	order, minimum, runID := 1, 1, 42
	execution := adoApproval.ApprovalExecutionOrderValues.AnyOrder
	permissions := adoApproval.ApprovalPermissionsValues.View
	modified := azuredevops.Time{Time: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)}
	step := adoApproval.ApprovalStep{
		Order:            &order,
		Status:           &stepStatus,
		ActualApprover:   pipelineApprovalIdentityOf("44444444-4444-4444-4444-444444444444"),
		AssignedApprover: pipelineApprovalIdentityOf("44444444-4444-4444-4444-444444444444"),
		LastModifiedOn:   &modified,
	}
	if comment != "" {
		step.Comment = &comment
	}
	return &adoApproval.Approval{
		Id:                   &id,
		Status:               &overall,
		ExecutionOrder:       &execution,
		MinRequiredApprovers: &minimum,
		Permissions:          &permissions,
		CreatedOn:            &modified,
		LastModifiedOn:       &modified,
		Instructions:         pipelineApprovalStr("check the plan"),
		BlockedApprovers:     &[]webapi.IdentityRef{*pipelineApprovalIdentityOf("55555555-5555-5555-5555-555555555555")},
		Pipeline:             &adoApproval.PipelineReference{Id: pipelineApprovalStr("7"), Name: pipelineApprovalStr("Contoso Web"), Owner: &adoApproval.PipelineOwnerReference{Id: &runID, Name: pipelineApprovalStr("20301231.1")}},
		Steps:                &[]adoApproval.ApprovalStep{step},
	}
}

func pipelineApprovalCreate(t *testing.T, r *PipelineApprovalResource, plan pipelineApprovalModel) (*resource.CreateResponse, pipelineApprovalModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: pipelineApprovalEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: pipelineApprovalPlanOf(t, plan)}, resp)
	var got pipelineApprovalModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

// pipelineApprovalCapture records the update body of the PATCH.
func pipelineApprovalCapture(mock *azdosdkmocks.MockPipelinesapprovalClient, sent *adoApproval.ApprovalUpdateParameters, project *string) {
	mock.EXPECT().UpdateApprovals(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoApproval.UpdateApprovalsArgs) (*[]adoApproval.Approval, error) {
			*project = *args.Project
			*sent = (*args.UpdateParameters)[0]
			return &[]adoApproval.Approval{}, nil
		},
	)
}

// pipelinesapproval-002/-003/-071: Create asks for the steps and permissions, waits for a stale
// read to catch up, and takes status and comment from the decision step.
func TestPipelineApprovalResource_Create_WaitsForReadToShowDecision(t *testing.T) {
	pipelineApprovalFastSettle(t)
	r, mock := pipelineApprovalTestResource(t)

	var sent adoApproval.ApprovalUpdateParameters
	var project string
	pipelineApprovalCapture(mock, &sent, &project)
	var expands []adoApproval.ApprovalDetailsExpandParameter
	reads := 0
	mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adoApproval.GetApprovalArgs) (*adoApproval.Approval, error) {
			expands = append(expands, *args.Expand)
			reads++
			if reads == 1 { // eventual consistency: the first read is the approval as it was
				return pipelineApprovalServed(adoApproval.ApprovalStatusValues.Pending, adoApproval.ApprovalStatusValues.Pending, ""), nil
			}
			return pipelineApprovalServed(adoApproval.ApprovalStatusValues.Approved, adoApproval.ApprovalStatusValues.Approved, "looks good"), nil
		},
	).Times(2)

	resp, got := pipelineApprovalCreate(t, r, pipelineApprovalCreatePlan("approved", types.StringValue("looks good")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, pipelineApprovalTestProject, project)
	assert.Equal(t, adoApproval.ApprovalStatusValues.Approved, *sent.Status)
	assert.Equal(t, "looks good", *sent.Comment)
	assert.Nil(t, sent.ReassignTo)
	assert.Nil(t, sent.DeferredTo)
	assert.Equal(t, 2, reads, "a stale read is read again")
	for _, e := range expands {
		assert.Equal(t, adoApproval.ApprovalDetailsExpandParameter("steps,permissions"), e)
	}

	assert.Equal(t, pipelineApprovalTestApproval, got.ID.ValueString())
	assert.Equal(t, "approved", got.Status.ValueString())
	assert.Equal(t, "looks good", got.Comment.ValueString())
	assert.Equal(t, "anyOrder", got.ExecutionOrder.ValueString())
	assert.EqualValues(t, 1, got.MinRequiredApprovers.ValueInt64())
	assert.Equal(t, "check the plan", got.Instructions.ValueString())
	assert.Equal(t, "view", got.Permissions.ValueString())
	assert.Equal(t, "2030-01-02T03:04:05Z", got.CreatedOn.ValueString())
	assert.Equal(t, "2030-01-02T03:04:05Z", got.LastModifiedOn.ValueString())
	assert.Len(t, got.BlockedApprovers.Elements(), 1)
	assert.Len(t, got.Steps.Elements(), 1)
	run, ok := got.Pipeline.Attributes()["run_id"].(types.Int64)
	require.True(t, ok)
	assert.EqualValues(t, 42, run.ValueInt64())
	assert.False(t, got.DeferredTo.IsUnknown() || got.ReassignTo.IsUnknown() || got.AssignedApprover.IsUnknown())
}

// pipelinesapproval-071: with several approvers the overall status stays pending after this
// decision; the resource still reports the decision it recorded and does not fail.
func TestPipelineApprovalResource_Create_KeepsDecisionWhileOverallStatusPending(t *testing.T) {
	pipelineApprovalFastSettle(t)
	r, mock := pipelineApprovalTestResource(t)
	var sent adoApproval.ApprovalUpdateParameters
	var project string
	pipelineApprovalCapture(mock, &sent, &project)
	mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(
		pipelineApprovalServed(adoApproval.ApprovalStatusValues.Pending, adoApproval.ApprovalStatusValues.Approved, "my part"), nil,
	)

	resp, got := pipelineApprovalCreate(t, r, pipelineApprovalCreatePlan("approved", types.StringUnknown()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "approved", got.Status.ValueString())
	assert.Equal(t, "my part", got.Comment.ValueString(), "an unset comment is the one the service holds for the decision")
}

// pipelinesapproval-008/-070: a deferral sends the status and the date.
func TestPipelineApprovalResource_Create_Deferral(t *testing.T) {
	pipelineApprovalFastSettle(t)
	r, mock := pipelineApprovalTestResource(t)
	var sent adoApproval.ApprovalUpdateParameters
	var project string
	pipelineApprovalCapture(mock, &sent, &project)
	mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(
		pipelineApprovalServed(adoApproval.ApprovalStatusValues.Deferred, adoApproval.ApprovalStatusValues.Deferred, "later"), nil,
	)

	plan := pipelineApprovalCreatePlan("deferred", types.StringValue("later"))
	plan.DeferredTo = types.StringValue("2030-05-06T07:08:09+02:00")
	resp, got := pipelineApprovalCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, adoApproval.ApprovalStatusValues.Deferred, *sent.Status)
	require.NotNil(t, sent.DeferredTo)
	assert.True(t, sent.DeferredTo.Time.Equal(time.Date(2030, 5, 6, 5, 8, 9, 0, time.UTC)))
	assert.Equal(t, "deferred", got.Status.ValueString())
	assert.Equal(t, "2030-05-06T07:08:09+02:00", got.DeferredTo.ValueString(), "the configured date is kept as written")
}

// pipelinesapproval-006/-007: a reassignment sends the new approver; the acting approver's step
// is selected with assigned_approver.
func TestPipelineApprovalResource_Create_ReassignAndAssignedApprover(t *testing.T) {
	pipelineApprovalFastSettle(t)
	r, mock := pipelineApprovalTestResource(t)
	var sent adoApproval.ApprovalUpdateParameters
	var project string
	pipelineApprovalCapture(mock, &sent, &project)
	served := pipelineApprovalServed(adoApproval.ApprovalStatusValues.Pending, adoApproval.ApprovalStatusValues.Pending, "")
	(*served.Steps)[0].AssignedApprover = pipelineApprovalIdentityOf(pipelineApprovalTestGroup)
	mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(served, nil)

	plan := pipelineApprovalCreatePlan("pending", types.StringValue("handover"))
	plan.ReassignTo = types.StringValue(pipelineApprovalTestGroup)
	resp, got := pipelineApprovalCreate(t, r, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, pipelineApprovalTestGroup, *sent.ReassignTo.Id)
	assert.Equal(t, "handover", *sent.Comment)
	assert.Equal(t, "pending", got.Status.ValueString())
	assert.Equal(t, "handover", got.Comment.ValueString(), "a reassignment's comment lives in the step history, so the configured one stays")

	// assigned_approver rides along with a decision.
	r2, mock2 := pipelineApprovalTestResource(t)
	var sent2 adoApproval.ApprovalUpdateParameters
	pipelineApprovalCapture(mock2, &sent2, &project)
	mock2.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(
		pipelineApprovalServed(adoApproval.ApprovalStatusValues.Approved, adoApproval.ApprovalStatusValues.Approved, ""), nil,
	)
	plan2 := pipelineApprovalCreatePlan("approved", types.StringNull())
	plan2.AssignedApprover = types.StringValue(pipelineApprovalTestGroup)
	resp2, _ := pipelineApprovalCreate(t, r2, plan2)
	require.False(t, resp2.Diagnostics.HasError(), "%v", resp2.Diagnostics)
	assert.Equal(t, pipelineApprovalTestGroup, *sent2.AssignedApprover.Id)
	assert.Nil(t, sent2.Comment, "an unset comment is not sent")
}

func TestPipelineApprovalResource_Create_Errors(t *testing.T) {
	pipelineApprovalFastSettle(t)

	t.Run("the service rejects the decision", func(t *testing.T) {
		r, mock := pipelineApprovalTestResource(t)
		mock.EXPECT().UpdateApprovals(gomock.Any(), gomock.Any()).Return(nil, errors.New("Approval is already in completed state"))
		resp, _ := pipelineApprovalCreate(t, r, pipelineApprovalCreatePlan("approved", types.StringNull()))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "already in completed state")
	})

	t.Run("the read never shows the decision", func(t *testing.T) {
		r, mock := pipelineApprovalTestResource(t)
		var sent adoApproval.ApprovalUpdateParameters
		var project string
		pipelineApprovalCapture(mock, &sent, &project)
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(
			pipelineApprovalServed(adoApproval.ApprovalStatusValues.Pending, adoApproval.ApprovalStatusValues.Pending, ""), nil,
		).MinTimes(1)
		resp, _ := pipelineApprovalCreate(t, r, pipelineApprovalCreatePlan("approved", types.StringNull()))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the update")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "status read: pending")
	})

	t.Run("the read fails", func(t *testing.T) {
		r, mock := pipelineApprovalTestResource(t)
		var sent adoApproval.ApprovalUpdateParameters
		var project string
		pipelineApprovalCapture(mock, &sent, &project)
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp, _ := pipelineApprovalCreate(t, r, pipelineApprovalCreatePlan("approved", types.StringNull()))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})

	t.Run("a cancelled context stops the wait", func(t *testing.T) {
		r, mock := pipelineApprovalTestResource(t)
		pipelineApprovalSettleTimeout = time.Minute
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(
			pipelineApprovalServed(adoApproval.ApprovalStatusValues.Pending, adoApproval.ApprovalStatusValues.Pending, ""), nil,
		).AnyTimes()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		approved := adoApproval.ApprovalStatusValues.Approved
		_, err := pipelineApprovalSettle(ctx, r.client, pipelineApprovalTestProject, uuid.MustParse(pipelineApprovalTestApproval),
			adoApproval.ApprovalUpdateParameters{Status: &approved})
		require.Error(t, err)
		assert.ErrorIs(t, err, context.Canceled)
	})
}

// pipelinesapproval-001: an in-place update sends the changed decision; one that changes nothing
// the service holds sends nothing.
func TestPipelineApprovalResource_Update(t *testing.T) {
	pipelineApprovalFastSettle(t)
	deferred := pipelineApprovalCreatePlan("deferred", types.StringValue("later"))
	deferred.DeferredTo = types.StringValue("2030-05-06T07:08:09Z")
	known := func(m pipelineApprovalModel) pipelineApprovalModel {
		m.ID = types.StringValue(pipelineApprovalTestApproval)
		return m
	}
	update := func(t *testing.T, r *PipelineApprovalResource, plan, state pipelineApprovalModel) (*resource.UpdateResponse, pipelineApprovalModel) {
		t.Helper()
		resp := &resource.UpdateResponse{State: pipelineApprovalStateOf(t, state)}
		r.Update(context.Background(), resource.UpdateRequest{Plan: pipelineApprovalPlanOf(t, plan), State: pipelineApprovalStateOf(t, state)}, resp)
		var got pipelineApprovalModel
		if !resp.Diagnostics.HasError() {
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
		}
		return resp, got
	}
	// state: a deferred approval as Create left it.
	stateModel := func(t *testing.T) pipelineApprovalModel {
		r, mock := pipelineApprovalTestResource(t)
		var sent adoApproval.ApprovalUpdateParameters
		var project string
		pipelineApprovalCapture(mock, &sent, &project)
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(
			pipelineApprovalServed(adoApproval.ApprovalStatusValues.Deferred, adoApproval.ApprovalStatusValues.Deferred, "later"), nil,
		)
		_, got := pipelineApprovalCreate(t, r, deferred)
		return got
	}

	t.Run("a deferred approval is approved in place", func(t *testing.T) {
		state := stateModel(t)
		plan := state
		plan.Status = types.StringValue("approved")
		plan.Comment = types.StringValue("now fine")
		plan.DeferredTo = types.StringNull()
		plan = pipelineApprovalUnknownComputedKeepingConfig(plan)

		r, mock := pipelineApprovalTestResource(t)
		var sent adoApproval.ApprovalUpdateParameters
		var project string
		pipelineApprovalCapture(mock, &sent, &project)
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(
			pipelineApprovalServed(adoApproval.ApprovalStatusValues.Approved, adoApproval.ApprovalStatusValues.Approved, "now fine"), nil,
		)

		resp, got := update(t, r, known(plan), state)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, adoApproval.ApprovalStatusValues.Approved, *sent.Status)
		assert.Equal(t, "now fine", *sent.Comment)
		assert.Nil(t, sent.DeferredTo)
		assert.Equal(t, "approved", got.Status.ValueString())
		assert.Equal(t, "now fine", got.Comment.ValueString())
	})

	t.Run("an unchanged plan sends nothing", func(t *testing.T) {
		state := stateModel(t)
		plan := pipelineApprovalUnknownComputedKeepingConfig(state)
		r, mock := pipelineApprovalTestResource(t)
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(
			pipelineApprovalServed(adoApproval.ApprovalStatusValues.Deferred, adoApproval.ApprovalStatusValues.Deferred, "later"), nil,
		)
		resp, got := update(t, r, known(plan), state)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "deferred", got.Status.ValueString())
	})

	t.Run("the service refuses to change a decision that was taken", func(t *testing.T) {
		state := stateModel(t)
		plan := state
		plan.Status = types.StringValue("rejected")
		plan = pipelineApprovalUnknownComputedKeepingConfig(plan)
		r, mock := pipelineApprovalTestResource(t)
		mock.EXPECT().UpdateApprovals(gomock.Any(), gomock.Any()).Return(nil, errors.New("Approval is already in completed state"))
		resp, _ := update(t, r, known(plan), state)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "already in completed state")
	})
}

// pipelineApprovalUnknownComputedKeepingConfig makes the server-reported attributes unknown, as
// the plan of an update is, but keeps the configured ones (comment included, as it is Optional
// and keeps its state value).
func pipelineApprovalUnknownComputedKeepingConfig(m pipelineApprovalModel) pipelineApprovalModel {
	comment := m.Comment
	m = pipelineApprovalUnknownComputed(m)
	m.Comment = comment
	return m
}

func TestPipelineApprovalUpdateParameters(t *testing.T) {
	base := func() pipelineApprovalModel {
		return pipelineApprovalModel{
			Status: types.StringValue("deferred"), Comment: types.StringValue("later"), DeferredTo: types.StringValue("2030-05-06T07:08:09Z"),
			ReassignTo: types.StringNull(), AssignedApprover: types.StringNull(),
		}
	}
	state := base()

	plan := base()
	assert.Nil(t, pipelineApprovalUpdateParameters(&plan, &state).Status, "nothing changed")

	plan = base()
	plan.DeferredTo = types.StringValue("2030-05-07T07:08:09Z")
	params := pipelineApprovalUpdateParameters(&plan, &state)
	require.NotNil(t, params.DeferredTo, "a new deferral date is a new decision")
	assert.Equal(t, adoApproval.ApprovalStatusValues.Deferred, *params.Status)

	plan = base()
	plan.Status = types.StringValue("pending")
	plan.ReassignTo = types.StringValue(pipelineApprovalTestGroup)
	params = pipelineApprovalUpdateParameters(&plan, &state)
	assert.Equal(t, adoApproval.ApprovalStatusValues.Pending, *params.Status)
	assert.Equal(t, pipelineApprovalTestGroup, *params.ReassignTo.Id)

	plan = base()
	plan.Status = types.StringValue("pending")
	plan.Comment = types.StringValue("only a comment")
	assert.Nil(t, pipelineApprovalUpdateParameters(&plan, &state).Status, "a pending status carries no decision to send")
}

func TestPipelineApprovalResource_Read(t *testing.T) {
	read := func(t *testing.T, r *PipelineApprovalResource, state pipelineApprovalModel) (*resource.ReadResponse, pipelineApprovalModel) {
		t.Helper()
		resp := &resource.ReadResponse{State: pipelineApprovalStateOf(t, state)}
		r.Read(context.Background(), resource.ReadRequest{State: pipelineApprovalStateOf(t, state)}, resp)
		var got pipelineApprovalModel
		if !resp.Diagnostics.HasError() && !resp.State.Raw.IsNull() {
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
		}
		return resp, got
	}
	prior := pipelineApprovalUnknownComputed(pipelineApprovalModel{
		ID: types.StringValue(pipelineApprovalTestApproval), ProjectID: types.StringValue(pipelineApprovalTestProject),
		ApprovalID: types.StringValue(pipelineApprovalTestApproval), Status: types.StringValue("approved"), Comment: types.StringValue("looks good"),
		DeferredTo: types.StringNull(), ReassignTo: types.StringNull(), AssignedApprover: types.StringNull(),
	})
	prior.ID = types.StringValue(pipelineApprovalTestApproval)

	t.Run("comment drift is refreshed from the decision step", func(t *testing.T) {
		r, mock := pipelineApprovalTestResource(t)
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(
			pipelineApprovalServed(adoApproval.ApprovalStatusValues.Approved, adoApproval.ApprovalStatusValues.Approved, "edited elsewhere"), nil,
		)
		resp, got := read(t, r, prior)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "edited elsewhere", got.Comment.ValueString())
		assert.Equal(t, "approved", got.Status.ValueString())
	})

	t.Run("an approval that is gone leaves the state", func(t *testing.T) {
		r, mock := pipelineApprovalTestResource(t)
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(nil, pipelineApprovalNotFoundError())
		resp, _ := read(t, r, prior)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("any other error is returned, not treated as gone", func(t *testing.T) {
		r, mock := pipelineApprovalTestResource(t)
		mock.EXPECT().GetApproval(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp, _ := read(t, r, prior)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

// pipelinesapproval-004: import by project and approval, then Read fills the rest.
func TestPipelineApprovalResource_ImportState(t *testing.T) {
	r, _ := pipelineApprovalTestResource(t)
	resp := &resource.ImportStateResponse{State: pipelineApprovalEmptyState(t)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: pipelineApprovalTestProject + "/" + pipelineApprovalTestApproval}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	// The rest of the attributes are null until Read; read them one at a time.
	for name, want := range map[string]string{"id": pipelineApprovalTestApproval, "project_id": pipelineApprovalTestProject, "approval_id": pipelineApprovalTestApproval} {
		var v types.String
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root(name), &v).HasError())
		assert.Equal(t, want, v.ValueString(), name)
	}

	for _, bad := range []string{"", "only-one", "a/b/c", "proj/not-a-uuid", "/" + pipelineApprovalTestApproval} {
		_, _, err := pipelineApprovalParseImportID(bad)
		assert.Error(t, err, "%q", bad)
	}
	project, id, err := pipelineApprovalParseImportID("Fabrikam/" + pipelineApprovalTestApproval)
	require.NoError(t, err)
	assert.Equal(t, "Fabrikam", project)
	assert.Equal(t, pipelineApprovalTestApproval, id)
}

func pipelineApprovalNotFoundError() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}
