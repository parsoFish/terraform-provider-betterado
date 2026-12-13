package release

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func flattenConditionsFramework(conditions *[]releaseapi.Condition) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: conditionAttrTypes}
	if conditions == nil || len(*conditions) == 0 {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	var diags diag.Diagnostics
	objs := make([]attr.Value, 0, len(*conditions))
	for _, c := range *conditions {
		ct := ""
		if c.ConditionType != nil {
			ct = string(*c.ConditionType)
		}
		name := ""
		if c.Name != nil {
			name = *c.Name
		}
		val := ""
		if c.Value != nil {
			val = *c.Value
		}
		result := types.BoolNull()
		if c.Result != nil {
			result = types.BoolValue(*c.Result)
		}
		obj, d := types.ObjectValue(conditionAttrTypes, map[string]attr.Value{
			"condition_type": types.StringValue(ct),
			"name":           types.StringValue(name),
			"value":          types.StringValue(val),
			"result":         result,
		})
		diags.Append(d...)
		objs = append(objs, obj)
	}
	list, d := types.ListValue(elemType, objs)
	diags.Append(d...)
	return list, diags
}

func flattenEnvironmentOptionsFramework(opts *releaseapi.EnvironmentOptions) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: environmentOptionsAttrTypes}
	if opts == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	//nolint:staticcheck // deprecated ADO fields preserved, as in provider 2.0.2
	emailType := ""
	if opts.EmailNotificationType != nil { //nolint:staticcheck
		emailType = *opts.EmailNotificationType //nolint:staticcheck
	}
	emailRecipients := ""
	if opts.EmailRecipients != nil { //nolint:staticcheck
		emailRecipients = *opts.EmailRecipients //nolint:staticcheck
	}
	timeoutMins := int64(0)
	if opts.TimeoutInMinutes != nil { //nolint:staticcheck
		timeoutMins = int64(*opts.TimeoutInMinutes) //nolint:staticcheck
	}
	obj, diags := types.ObjectValue(environmentOptionsAttrTypes, map[string]attr.Value{
		"email_notification_type":                              types.StringValue(emailType),
		"email_recipients":                                     types.StringValue(emailRecipients),
		"skip_artifacts_download":                              types.BoolValue(converter.ToBool(opts.SkipArtifactsDownload, false)), //nolint:staticcheck
		"timeout_in_minutes":                                   types.Int64Value(timeoutMins),
		"enable_access_token":                                  types.BoolValue(converter.ToBool(opts.EnableAccessToken, false)), //nolint:staticcheck
		"publish_deployment_status":                            types.BoolValue(converter.ToBool(opts.PublishDeploymentStatus, false)),
		"badge_enabled":                                        types.BoolValue(converter.ToBool(opts.BadgeEnabled, false)),
		"auto_link_workitems":                                  types.BoolValue(converter.ToBool(opts.AutoLinkWorkItems, false)),
		"pull_request_deployment_enabled":                      types.BoolValue(converter.ToBool(opts.PullRequestDeploymentEnabled, false)),
		"publish_deployment_status_to_devops_project_settings": types.BoolValue(false),
	})
	if diags.HasError() {
		return types.ListValueMust(elemType, []attr.Value{}), diags
	}
	list, d := types.ListValue(elemType, []attr.Value{obj})
	diags.Append(d...)
	return list, diags
}

func flattenRetentionPolicyFramework(rp *releaseapi.EnvironmentRetentionPolicy) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: retentionPolicyAttrTypes}
	if rp == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	dtk := int64(30)
	if rp.DaysToKeep != nil {
		dtk = int64(*rp.DaysToKeep)
	}
	rtk := int64(3)
	if rp.ReleasesToKeep != nil {
		rtk = int64(*rp.ReleasesToKeep)
	}
	obj, diags := types.ObjectValue(retentionPolicyAttrTypes, map[string]attr.Value{
		"days_to_keep":     types.Int64Value(dtk),
		"releases_to_keep": types.Int64Value(rtk),
		"retain_build":     types.BoolValue(converter.ToBool(rp.RetainBuild, true)),
	})
	if diags.HasError() {
		return types.ListValueMust(elemType, []attr.Value{}), diags
	}
	list, d := types.ListValue(elemType, []attr.Value{obj})
	diags.Append(d...)
	return list, diags
}

func flattenApprovalsFramework(approvals *releaseapi.ReleaseDefinitionApprovals) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: approvalAttrTypes}
	if approvals == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}

	var diags diag.Diagnostics

	// Approvers
	var approverObjs []attr.Value
	if approvals.Approvals != nil {
		for _, step := range *approvals.Approvals {
			approverID := ""
			if step.Approver != nil && step.Approver.Id != nil {
				approverID = *step.Approver.Id
			}
			// ADO omits the Approver identity for automated approval steps.
			// Represent them consistently with the null UUID so that the plan
			// config value ("00000000-0000-0000-0000-000000000000") round-trips
			// without a perpetual diff.
			if approverID == "" && converter.ToBool(step.IsAutomated, false) {
				approverID = "00000000-0000-0000-0000-000000000000"
			}
			rank := int64(1)
			if step.Rank != nil {
				rank = int64(*step.Rank)
			}
			displayName, uniqueName := types.StringNull(), types.StringNull()
			if step.Approver != nil {
				displayName = releaseDefinitionBindingStringValue(step.Approver.DisplayName)
				uniqueName = releaseDefinitionBindingStringValue(step.Approver.UniqueName)
			}
			stepID := types.Int64Null()
			if step.Id != nil {
				stepID = types.Int64Value(int64(*step.Id))
			}
			obj, d := types.ObjectValue(approverAttrTypes, map[string]attr.Value{
				"id":                 types.StringValue(approverID),
				"is_automated":       types.BoolValue(converter.ToBool(step.IsAutomated, false)),
				"is_notification_on": types.BoolValue(converter.ToBool(step.IsNotificationOn, false)),
				"rank":               types.Int64Value(rank),
				"display_name":       displayName,
				"unique_name":        uniqueName,
				"step_id":            stepID,
			})
			diags.Append(d...)
			approverObjs = append(approverObjs, obj)
		}
	}
	approverList, d := types.ListValue(types.ObjectType{AttrTypes: approverAttrTypes}, approverObjs)
	diags.Append(d...)

	// ApprovalOptions
	var optObjs []attr.Value
	if approvals.ApprovalOptions != nil {
		o := approvals.ApprovalOptions
		reqCount := int64(0)
		if o.RequiredApproverCount != nil {
			reqCount = int64(*o.RequiredApproverCount)
		}
		timeoutMin := int64(0)
		if o.TimeoutInMinutes != nil {
			timeoutMin = int64(*o.TimeoutInMinutes)
		}
		execOrder := "beforeGates"
		if o.ExecutionOrder != nil {
			execOrder = string(*o.ExecutionOrder)
		}
		obj, d := types.ObjectValue(approvalOptionsAttrTypes, map[string]attr.Value{
			"required_approver_count":         types.Int64Value(reqCount),
			"release_creator_can_be_approver": types.BoolValue(converter.ToBool(o.ReleaseCreatorCanBeApprover, false)),
			"enforce_identity_revalidation":   types.BoolValue(converter.ToBool(o.EnforceIdentityRevalidation, false)),
			"timeout_in_minutes":              types.Int64Value(timeoutMin),
			"execution_order":                 types.StringValue(execOrder),
			"auto_triggered_and_previous_environment_approved_can_be_skipped": types.BoolValue(converter.ToBool(o.AutoTriggeredAndPreviousEnvironmentApprovedCanBeSkipped, false)),
		})
		diags.Append(d...)
		optObjs = append(optObjs, obj)
	}
	optList, d := types.ListValue(types.ObjectType{AttrTypes: approvalOptionsAttrTypes}, optObjs)
	diags.Append(d...)

	obj, d := types.ObjectValue(approvalAttrTypes, map[string]attr.Value{
		"approver":         approverList,
		"approval_options": optList,
	})
	diags.Append(d...)

	list, d := types.ListValue(elemType, []attr.Value{obj})
	diags.Append(d...)
	return list, diags
}
