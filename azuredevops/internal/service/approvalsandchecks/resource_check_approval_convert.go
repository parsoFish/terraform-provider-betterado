package approvalsandchecks

import (
	"context"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

const (
	approvalExecutionOrderAny        = "anyOrder"
	approvalExecutionOrderInSequence = "inSequence"
	// approvalDefaultTimeout is the longest timeout, in minutes, an approval accepts
	// and the value the service assigns when none is sent.
	approvalDefaultTimeout = 43200
)

// approvalIssueAttrTypes is the object type of the computed issue attribute.
var approvalIssueAttrTypes = map[string]attr.Type{
	"type":             types.StringType,
	"message":          types.StringType,
	"detailed_message": types.StringType,
}

func expandApprovalFW(ctx context.Context, model *approvalModel) (*pipelineschecksextras.CheckConfiguration, diag.Diagnostics) {
	var diags diag.Diagnostics
	checkID := 0
	if !model.ID.IsNull() && model.ID.ValueString() != "" {
		var atoiErr error
		checkID, atoiErr = strconv.Atoi(model.ID.ValueString())
		if atoiErr != nil {
			diags.AddError("Invalid check ID", atoiErr.Error())
			return nil, diags
		}
	}
	version := int(model.Version.ValueInt64())
	timeout := int(model.Timeout.ValueInt64())
	if timeout == 0 {
		timeout = approvalDefaultTimeout
	}
	approvers, d := approvalIdentityRefs(ctx, model.Approvers)
	diags.Append(d...)
	blocked, d := approvalIdentityRefs(ctx, model.BlockedApprovers)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	executionOrder := model.ExecutionOrder.ValueString()
	if model.ExecutionOrder.IsNull() || model.ExecutionOrder.IsUnknown() || executionOrder == "" {
		executionOrder = approvalExecutionOrderAny
	}
	settings := map[string]interface{}{
		"instructions":              model.Instructions.ValueString(),
		"minRequiredApprovers":      int(model.MinimumRequiredApprovers.ValueInt64()),
		"requesterCannotBeApprover": !model.RequesterCanApprove.ValueBool(),
		"approvers":                 approvers,
		"blockedApprovers":          blocked,
		"executionOrder":            executionOrder,
	}
	check := &pipelineschecksextras.CheckConfiguration{
		Type:     approvalAndCheckType.Approval,
		Settings: settings,
		Resource: &pipelineschecksextras.Resource{
			Id: converter.String(model.TargetResourceID.ValueString()), Type: converter.String(model.TargetResourceType.ValueString()),
		},
		Version: &version,
		Timeout: &timeout,
	}
	if checkID != 0 {
		check.Id = &checkID
	}
	return check, diags
}

// approvalIdentityRefs turns a list of identity ids into the settings JSON shape.
func approvalIdentityRefs(ctx context.Context, list types.List) ([]interface{}, diag.Diagnostics) {
	var diags diag.Diagnostics
	refs := make([]interface{}, 0)
	if list.IsNull() || list.IsUnknown() {
		return refs, diags
	}
	var ids []string
	diags.Append(list.ElementsAs(ctx, &ids, false)...)
	if diags.HasError() {
		return refs, diags
	}
	for _, id := range ids {
		refs = append(refs, map[string]interface{}{"id": id})
	}
	return refs, diags
}

func flattenApprovalFW(ctx context.Context, model *approvalModel, check *pipelineschecksextras.CheckConfiguration) diag.Diagnostics {
	var diags diag.Diagnostics
	if check.Id == nil {
		diags.AddError("Error reading approval check", "the service returned a check configuration without an id")
		return diags
	}
	model.ID = types.StringValue(strconv.Itoa(*check.Id))
	model.TargetResourceName = types.StringValue("")
	if check.Resource != nil {
		if check.Resource.Id != nil {
			model.TargetResourceID = types.StringValue(*check.Resource.Id)
		}
		if check.Resource.Type != nil {
			model.TargetResourceType = types.StringValue(*check.Resource.Type)
		}
		if check.Resource.Name != nil {
			model.TargetResourceName = types.StringValue(*check.Resource.Name)
		}
	}
	model.CheckTypeName = types.StringValue("")
	if check.Type != nil && check.Type.Name != nil {
		model.CheckTypeName = types.StringValue(*check.Type.Name)
	}
	model.CreatedBy = types.StringValue(approvalIdentityName(check.CreatedBy))
	model.ModifiedBy = types.StringValue(approvalIdentityName(check.ModifiedBy))
	model.CreatedOn = types.StringValue(approvalTimestamp(check.CreatedOn))
	model.ModifiedOn = types.StringValue(approvalTimestamp(check.ModifiedOn))
	issue, d := approvalFlattenIssue(check.Issue)
	diags.Append(d...)
	model.Issue = issue
	if check.Timeout != nil {
		model.Timeout = types.Int64Value(int64(*check.Timeout))
	}
	if check.Version != nil {
		model.Version = types.Int64Value(int64(*check.Version))
	}
	settingsMap, err := settingsAsMap(check.Settings)
	if err != nil {
		diags.AddError("Error parsing approval check settings", err.Error())
		return diags
	}
	// The service leaves a setting out of the document while it holds its zero value
	// (requesterCannotBeApprover false, no instructions, no minimum), so an absent
	// key reads as that value: an imported check has no prior state to keep.
	model.Instructions = types.StringValue("")
	if v, ok := settingsMap["instructions"].(string); ok {
		model.Instructions = types.StringValue(v)
	}
	model.MinimumRequiredApprovers = types.Int64Value(0)
	if v, ok := settingsMap["minRequiredApprovers"].(float64); ok {
		model.MinimumRequiredApprovers = types.Int64Value(int64(v))
	}
	model.RequesterCanApprove = types.BoolValue(true)
	if v, ok := settingsMap["requesterCannotBeApprover"].(bool); ok {
		model.RequesterCanApprove = types.BoolValue(!v)
	}
	// The service omits executionOrder while it is the default.
	model.ExecutionOrder = types.StringValue(approvalExecutionOrderAny)
	if v, ok := settingsMap["executionOrder"].(string); ok && v != "" {
		model.ExecutionOrder = types.StringValue(v)
	}
	approvers, d := approvalFlattenIdentityIDs(ctx, settingsMap["approvers"])
	diags.Append(d...)
	if approvers != nil {
		model.Approvers = *approvers
	}
	blocked, d := approvalFlattenIdentityIDs(ctx, settingsMap["blockedApprovers"])
	diags.Append(d...)
	if blocked != nil {
		model.BlockedApprovers = *blocked
	} else {
		model.BlockedApprovers = types.ListValueMust(types.StringType, []attr.Value{})
	}
	return diags
}

// approvalFlattenIdentityIDs reads the id of each identity in a settings list. It
// returns nil when the settings carry no such list.
func approvalFlattenIdentityIDs(ctx context.Context, raw interface{}) (*types.List, diag.Diagnostics) {
	identities, ok := raw.([]interface{})
	if !ok {
		return nil, nil
	}
	ids := make([]string, 0, len(identities))
	for _, item := range identities {
		if m, ok := item.(map[string]interface{}); ok {
			if id, ok := m["id"].(string); ok {
				ids = append(ids, id)
			}
		}
	}
	list, diags := types.ListValueFrom(ctx, types.StringType, ids)
	return &list, diags
}

func approvalIdentityName(ref *webapi.IdentityRef) string {
	if ref == nil || ref.DisplayName == nil {
		return ""
	}
	return *ref.DisplayName
}

func approvalTimestamp(t *azuredevops.Time) string {
	if t == nil || t.Time.IsZero() {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339Nano)
}

// approvalFlattenIssue returns a null object when the service reports no issue.
func approvalFlattenIssue(issue *pipelineschecksextras.CheckIssue) (types.Object, diag.Diagnostics) {
	if issue == nil {
		return types.ObjectNull(approvalIssueAttrTypes), nil
	}
	str := func(s *string) types.String {
		if s == nil {
			return types.StringValue("")
		}
		return types.StringValue(*s)
	}
	issueType := ""
	if issue.Type != nil {
		issueType = string(*issue.Type)
	}
	return types.ObjectValue(approvalIssueAttrTypes, map[string]attr.Value{
		"type":             types.StringValue(issueType),
		"message":          str(issue.Message),
		"detailed_message": str(issue.DetailedMessage),
	})
}
