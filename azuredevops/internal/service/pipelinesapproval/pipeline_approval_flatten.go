package pipelinesapproval

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// pipelineApprovalIdentityAttrTypes is the shape of every identity (an approver, a blocked
// approver, an actor) the approval reports.
var pipelineApprovalIdentityAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
}

var pipelineApprovalHistoryAttrTypes = map[string]attr.Type{
	"assigned_to": types.ObjectType{AttrTypes: pipelineApprovalIdentityAttrTypes},
	"comment":     types.StringType,
	"created_by":  types.ObjectType{AttrTypes: pipelineApprovalIdentityAttrTypes},
	"created_on":  types.StringType,
}

var pipelineApprovalStepAttrTypes = map[string]attr.Type{
	"order":             types.Int64Type,
	"status":            types.StringType,
	"comment":           types.StringType,
	"permissions":       types.StringType,
	"initiated_on":      types.StringType,
	"last_modified_on":  types.StringType,
	"deferred_to":       types.StringType,
	"actual_approver":   types.ObjectType{AttrTypes: pipelineApprovalIdentityAttrTypes},
	"assigned_approver": types.ObjectType{AttrTypes: pipelineApprovalIdentityAttrTypes},
	"last_modified_by":  types.ObjectType{AttrTypes: pipelineApprovalIdentityAttrTypes},
	"history":           types.ListType{ElemType: types.ObjectType{AttrTypes: pipelineApprovalHistoryAttrTypes}},
}

var pipelineApprovalPipelineAttrTypes = map[string]attr.Type{
	"id":       types.StringType,
	"name":     types.StringType,
	"run_id":   types.Int64Type,
	"run_name": types.StringType,
}

// pipelineApprovalServerState is everything the service reports about an approval, in Terraform
// values. The resource and the data source both copy it into their own model.
type pipelineApprovalServerState struct {
	// OverallStatus is the status of the approval as a whole (null when the service sent none).
	OverallStatus        types.String
	CreatedOn            types.String
	LastModifiedOn       types.String
	ExecutionOrder       types.String
	MinRequiredApprovers types.Int64
	Instructions         types.String
	Permissions          types.String
	BlockedApprovers     types.List
	Pipeline             types.Object
	Steps                types.List
}

// pipelineApprovalFlatten converts an approval into Terraform values. Every field the service
// omitted is null, never unknown, so a state built from it is always fully known.
func pipelineApprovalFlatten(a *adoApproval.Approval) (pipelineApprovalServerState, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := pipelineApprovalServerState{
		OverallStatus:        types.StringNull(),
		CreatedOn:            pipelineApprovalTime(a.CreatedOn),
		LastModifiedOn:       pipelineApprovalTime(a.LastModifiedOn),
		ExecutionOrder:       types.StringNull(),
		MinRequiredApprovers: types.Int64Null(),
		Instructions:         types.StringPointerValue(a.Instructions),
		Permissions:          types.StringNull(),
	}
	if a.Status != nil {
		out.OverallStatus = types.StringValue(string(*a.Status))
	}
	if a.ExecutionOrder != nil {
		out.ExecutionOrder = types.StringValue(string(*a.ExecutionOrder))
	}
	if a.MinRequiredApprovers != nil {
		out.MinRequiredApprovers = types.Int64Value(int64(*a.MinRequiredApprovers))
	}
	if a.Permissions != nil {
		out.Permissions = types.StringValue(string(*a.Permissions))
	}

	var d diag.Diagnostics
	out.BlockedApprovers, d = pipelineApprovalIdentityList(a.BlockedApprovers)
	diags.Append(d...)
	out.Pipeline, d = pipelineApprovalPipeline(a.Pipeline)
	diags.Append(d...)
	out.Steps, d = pipelineApprovalSteps(a.Steps)
	diags.Append(d...)
	return out, diags
}

func pipelineApprovalTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func pipelineApprovalIdentity(ref *webapi.IdentityRef) (types.Object, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: pipelineApprovalIdentityAttrTypes}
	if ref == nil {
		return types.ObjectNull(objType.AttrTypes), nil
	}
	return types.ObjectValue(objType.AttrTypes, map[string]attr.Value{
		"id":           types.StringPointerValue(ref.Id),
		"display_name": types.StringPointerValue(ref.DisplayName),
		"unique_name":  types.StringPointerValue(ref.UniqueName),
	})
}

func pipelineApprovalIdentityList(refs *[]webapi.IdentityRef) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: pipelineApprovalIdentityAttrTypes}
	values := []attr.Value{}
	if refs != nil {
		for i := range *refs {
			obj, d := pipelineApprovalIdentity(&(*refs)[i])
			diags.Append(d...)
			values = append(values, obj)
		}
	}
	list, d := types.ListValue(elemType, values)
	diags.Append(d...)
	return list, diags
}

func pipelineApprovalPipeline(p *adoApproval.PipelineReference) (types.Object, diag.Diagnostics) {
	if p == nil {
		return types.ObjectNull(pipelineApprovalPipelineAttrTypes), nil
	}
	runID, runName := types.Int64Null(), types.StringNull()
	if p.Owner != nil {
		if p.Owner.Id != nil {
			runID = types.Int64Value(int64(*p.Owner.Id))
		}
		runName = types.StringPointerValue(p.Owner.Name)
	}
	return types.ObjectValue(pipelineApprovalPipelineAttrTypes, map[string]attr.Value{
		"id":       types.StringPointerValue(p.Id),
		"name":     types.StringPointerValue(p.Name),
		"run_id":   runID,
		"run_name": runName,
	})
}

func pipelineApprovalSteps(steps *[]adoApproval.ApprovalStep) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: pipelineApprovalStepAttrTypes}
	values := []attr.Value{}
	if steps != nil {
		for i := range *steps {
			obj, d := pipelineApprovalStep(&(*steps)[i])
			diags.Append(d...)
			values = append(values, obj)
		}
	}
	list, d := types.ListValue(elemType, values)
	diags.Append(d...)
	return list, diags
}

func pipelineApprovalStep(s *adoApproval.ApprovalStep) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	order := types.Int64Null()
	if s.Order != nil {
		order = types.Int64Value(int64(*s.Order))
	}
	status, permissions := types.StringNull(), types.StringNull()
	if s.Status != nil {
		status = types.StringValue(string(*s.Status))
	}
	if s.Permissions != nil {
		permissions = types.StringValue(string(*s.Permissions))
	}
	actual, d := pipelineApprovalIdentity(s.ActualApprover)
	diags.Append(d...)
	assigned, d := pipelineApprovalIdentity(s.AssignedApprover)
	diags.Append(d...)
	modifiedBy, d := pipelineApprovalIdentity(s.LastModifiedBy)
	diags.Append(d...)
	history, d := pipelineApprovalHistory(s.History)
	diags.Append(d...)

	obj, d := types.ObjectValue(pipelineApprovalStepAttrTypes, map[string]attr.Value{
		"order":             order,
		"status":            status,
		"comment":           types.StringPointerValue(s.Comment),
		"permissions":       permissions,
		"initiated_on":      pipelineApprovalTime(s.InitiatedOn),
		"last_modified_on":  pipelineApprovalTime(s.LastModifiedOn),
		"deferred_to":       pipelineApprovalTime(s.DeferredTo),
		"actual_approver":   actual,
		"assigned_approver": assigned,
		"last_modified_by":  modifiedBy,
		"history":           history,
	})
	diags.Append(d...)
	return obj, diags
}

func pipelineApprovalHistory(history *[]adoApproval.ApprovalStepHistory) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: pipelineApprovalHistoryAttrTypes}
	values := []attr.Value{}
	if history != nil {
		for i := range *history {
			h := &(*history)[i]
			assigned, d := pipelineApprovalIdentity(h.AssignedTo)
			diags.Append(d...)
			createdBy, d := pipelineApprovalIdentity(h.CreatedBy)
			diags.Append(d...)
			obj, d := types.ObjectValue(pipelineApprovalHistoryAttrTypes, map[string]attr.Value{
				"assigned_to": assigned,
				"comment":     types.StringPointerValue(h.Comment),
				"created_by":  createdBy,
				"created_on":  pipelineApprovalTime(h.CreatedOn),
			})
			diags.Append(d...)
			values = append(values, obj)
		}
	}
	list, d := types.ListValue(elemType, values)
	diags.Append(d...)
	return list, diags
}
