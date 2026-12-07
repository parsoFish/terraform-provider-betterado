package pipelinesapproval

import (
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// pipelineApprovalsIdentityModel is the state model of an identity reference.
type pipelineApprovalsIdentityModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	UniqueName  types.String `tfsdk:"unique_name"`
	Descriptor  types.String `tfsdk:"descriptor"`
}

type pipelineApprovalsHistoryModel struct {
	AssignedTo *pipelineApprovalsIdentityModel `tfsdk:"assigned_to"`
	Comment    types.String                    `tfsdk:"comment"`
	CreatedBy  *pipelineApprovalsIdentityModel `tfsdk:"created_by"`
	CreatedOn  types.String                    `tfsdk:"created_on"`
}

type pipelineApprovalsStepModel struct {
	ActualApprover   *pipelineApprovalsIdentityModel `tfsdk:"actual_approver"`
	AssignedApprover *pipelineApprovalsIdentityModel `tfsdk:"assigned_approver"`
	Comment          types.String                    `tfsdk:"comment"`
	DeferredTo       types.String                    `tfsdk:"deferred_to"`
	History          []pipelineApprovalsHistoryModel `tfsdk:"history"`
	InitiatedOn      types.String                    `tfsdk:"initiated_on"`
	LastModifiedBy   *pipelineApprovalsIdentityModel `tfsdk:"last_modified_by"`
	LastModifiedOn   types.String                    `tfsdk:"last_modified_on"`
	Order            types.Int64                     `tfsdk:"order"`
	Permissions      types.String                    `tfsdk:"permissions"`
	Status           types.String                    `tfsdk:"status"`
}

type pipelineApprovalsPipelineModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	RunID   types.String `tfsdk:"run_id"`
	RunName types.String `tfsdk:"run_name"`
}

// approvalItemModel is the nested model for each approval in the list.
type approvalItemModel struct {
	ID                   types.String                     `tfsdk:"id"`
	Status               types.String                     `tfsdk:"status"`
	Comment              types.String                     `tfsdk:"comment"`
	Instructions         types.String                     `tfsdk:"instructions"`
	ApprovedByID         types.String                     `tfsdk:"approved_by_id"`
	CreatedOn            types.String                     `tfsdk:"created_on"`
	LastModifiedOn       types.String                     `tfsdk:"last_modified_on"`
	ExecutionOrder       types.String                     `tfsdk:"execution_order"`
	MinRequiredApprovers types.Int64                      `tfsdk:"min_required_approvers"`
	BlockedApprovers     []pipelineApprovalsIdentityModel `tfsdk:"blocked_approvers"`
	Permissions          types.String                     `tfsdk:"permissions"`
	Pipeline             *pipelineApprovalsPipelineModel  `tfsdk:"pipeline"`
	Steps                []pipelineApprovalsStepModel     `tfsdk:"steps"`
}

func pipelineApprovalsString(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func pipelineApprovalsTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func pipelineApprovalsIdentity(i *webapi.IdentityRef) *pipelineApprovalsIdentityModel {
	if i == nil {
		return nil
	}
	return &pipelineApprovalsIdentityModel{
		ID:          pipelineApprovalsString(i.Id),
		DisplayName: pipelineApprovalsString(i.DisplayName),
		UniqueName:  pipelineApprovalsString(i.UniqueName),
		Descriptor:  pipelineApprovalsString(i.Descriptor),
	}
}

func pipelineApprovalsIdentities(in *[]webapi.IdentityRef) []pipelineApprovalsIdentityModel {
	if in == nil {
		return nil
	}
	out := make([]pipelineApprovalsIdentityModel, 0, len(*in))
	for i := range *in {
		out = append(out, *pipelineApprovalsIdentity(&(*in)[i]))
	}
	return out
}

func pipelineApprovalsPermissions(p *adoApproval.ApprovalPermissions) types.String {
	if p == nil {
		return types.StringNull()
	}
	return pipelineApprovalsString((*string)(p))
}

func pipelineApprovalsHistory(in *[]adoApproval.ApprovalStepHistory) []pipelineApprovalsHistoryModel {
	if in == nil {
		return nil
	}
	out := make([]pipelineApprovalsHistoryModel, 0, len(*in))
	for _, h := range *in {
		out = append(out, pipelineApprovalsHistoryModel{
			AssignedTo: pipelineApprovalsIdentity(h.AssignedTo),
			Comment:    pipelineApprovalsString(h.Comment),
			CreatedBy:  pipelineApprovalsIdentity(h.CreatedBy),
			CreatedOn:  pipelineApprovalsTime(h.CreatedOn),
		})
	}
	return out
}

func pipelineApprovalsSteps(in *[]adoApproval.ApprovalStep) []pipelineApprovalsStepModel {
	if in == nil {
		return nil
	}
	out := make([]pipelineApprovalsStepModel, 0, len(*in))
	for _, s := range *in {
		step := pipelineApprovalsStepModel{
			ActualApprover:   pipelineApprovalsIdentity(s.ActualApprover),
			AssignedApprover: pipelineApprovalsIdentity(s.AssignedApprover),
			Comment:          pipelineApprovalsString(s.Comment),
			DeferredTo:       pipelineApprovalsTime(s.DeferredTo),
			History:          pipelineApprovalsHistory(s.History),
			InitiatedOn:      pipelineApprovalsTime(s.InitiatedOn),
			LastModifiedBy:   pipelineApprovalsIdentity(s.LastModifiedBy),
			LastModifiedOn:   pipelineApprovalsTime(s.LastModifiedOn),
			Order:            types.Int64Null(),
			Permissions:      pipelineApprovalsPermissions(s.Permissions),
			Status:           types.StringNull(),
		}
		if s.Order != nil {
			step.Order = types.Int64Value(int64(*s.Order))
		}
		if s.Status != nil {
			step.Status = types.StringValue(string(*s.Status))
		}
		out = append(out, step)
	}
	return out
}

func pipelineApprovalsPipeline(p *adoApproval.PipelineReference) *pipelineApprovalsPipelineModel {
	if p == nil {
		return nil
	}
	out := &pipelineApprovalsPipelineModel{
		ID:      pipelineApprovalsString(p.Id),
		Name:    pipelineApprovalsString(p.Name),
		RunID:   types.StringNull(),
		RunName: types.StringNull(),
	}
	if p.Owner != nil {
		if p.Owner.Id != nil {
			out.RunID = types.StringValue(strconv.Itoa(*p.Owner.Id))
		}
		out.RunName = pipelineApprovalsString(p.Owner.Name)
	}
	return out
}

// pipelineApprovalsOwnedByRun reports whether the approval belongs to the given pipeline run.
func pipelineApprovalsOwnedByRun(a adoApproval.Approval, runID int) bool {
	return a.Pipeline != nil && a.Pipeline.Owner != nil && a.Pipeline.Owner.Id != nil && *a.Pipeline.Owner.Id == runID
}

// pipelineApprovalsFlatten maps one approval to its state model.
func pipelineApprovalsFlatten(a adoApproval.Approval) approvalItemModel {
	item := approvalItemModel{
		ID:                   types.StringNull(),
		Status:               types.StringNull(),
		Comment:              types.StringNull(),
		Instructions:         pipelineApprovalsString(a.Instructions),
		ApprovedByID:         types.StringNull(),
		CreatedOn:            pipelineApprovalsTime(a.CreatedOn),
		LastModifiedOn:       pipelineApprovalsTime(a.LastModifiedOn),
		ExecutionOrder:       types.StringNull(),
		MinRequiredApprovers: types.Int64Null(),
		BlockedApprovers:     pipelineApprovalsIdentities(a.BlockedApprovers),
		Permissions:          pipelineApprovalsPermissions(a.Permissions),
		Pipeline:             pipelineApprovalsPipeline(a.Pipeline),
		Steps:                pipelineApprovalsSteps(a.Steps),
	}
	if a.Id != nil {
		item.ID = types.StringValue(a.Id.String())
	}
	if a.Status != nil {
		item.Status = types.StringValue(string(*a.Status))
	}
	if a.ExecutionOrder != nil {
		item.ExecutionOrder = types.StringValue(string(*a.ExecutionOrder))
	}
	if a.MinRequiredApprovers != nil {
		item.MinRequiredApprovers = types.Int64Value(int64(*a.MinRequiredApprovers))
	}
	if a.Steps != nil {
		for _, s := range *a.Steps {
			if item.ApprovedByID.IsNull() && s.ActualApprover != nil {
				item.ApprovedByID = pipelineApprovalsString(s.ActualApprover.Id)
			}
			if item.Comment.IsNull() {
				item.Comment = pipelineApprovalsString(s.Comment)
			}
		}
	}
	return item
}
