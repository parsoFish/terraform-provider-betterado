package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

// branchControlDefaultTimeout is the timeout, in minutes, the service applies to a check
// created without one.
const branchControlDefaultTimeout = 1440

// branchControlTimeoutMax is the largest timeout the API accepts (a 32-bit signed integer).
const branchControlTimeoutMax = 2147483647

// branchControlSettleTimeout and branchControlSettleInterval bound how long a write waits for
// the service to serve the configuration it just stored when the write's own response is
// incomplete. They are variables so the unit tests can shorten them.
var (
	branchControlSettleTimeout  time.Duration // zero: the retry package's default
	branchControlSettleInterval time.Duration // zero: the retry package's default
)

// branchControlModel is the Terraform model shared by the branch control check resource and
// data source.
type branchControlModel struct {
	ID                            types.String `tfsdk:"id"`
	ProjectID                     types.String `tfsdk:"project_id"`
	TargetResourceID              types.String `tfsdk:"target_resource_id"`
	TargetResourceType            types.String `tfsdk:"target_resource_type"`
	TargetResourceName            types.String `tfsdk:"target_resource_name"`
	CheckTypeName                 types.String `tfsdk:"check_type_name"`
	DisplayName                   types.String `tfsdk:"display_name"`
	AllowedBranches               types.String `tfsdk:"allowed_branches"`
	VerifyBranchProtection        types.Bool   `tfsdk:"verify_branch_protection"`
	IgnoreUnknownProtectionStatus types.Bool   `tfsdk:"ignore_unknown_protection_status"`
	LinkedVariableGroup           types.String `tfsdk:"linked_variable_group"`
	RetryInterval                 types.Int64  `tfsdk:"retry_interval"`
	Timeout                       types.Int64  `tfsdk:"timeout"`
	Version                       types.Int64  `tfsdk:"version"`
	CreatedBy                     types.String `tfsdk:"created_by"`
	CreatedOn                     types.String `tfsdk:"created_on"`
	ModifiedBy                    types.String `tfsdk:"modified_by"`
	ModifiedOn                    types.String `tfsdk:"modified_on"`
	Issue                         types.Object `tfsdk:"issue"`
}

// branchControlIssueAttrTypes is the attribute type map of the issue object.
var branchControlIssueAttrTypes = map[string]attr.Type{
	"type":             types.StringType,
	"message":          types.StringType,
	"detailed_message": types.StringType,
}

func expandBranchControlFW(model *branchControlModel) *pipelineschecksextras.CheckConfiguration {
	checkID := 0
	if !model.ID.IsNull() && !model.ID.IsUnknown() && model.ID.ValueString() != "" {
		checkID, _ = strconv.Atoi(model.ID.ValueString()) //nolint:errcheck // ID was written as an integer by the provider; cannot fail
	}
	version := int(model.Version.ValueInt64())
	timeout := int(model.Timeout.ValueInt64())
	if timeout == 0 {
		timeout = branchControlDefaultTimeout
	}
	verifyBranchProtection := model.VerifyBranchProtection.ValueBool()
	inputs := map[string]interface{}{
		"allowedBranches":          model.AllowedBranches.ValueString(),
		"ensureProtectionOfBranch": strconv.FormatBool(verifyBranchProtection),
	}
	if verifyBranchProtection {
		inputs["allowUnknownStatusBranch"] = strconv.FormatBool(model.IgnoreUnknownProtectionStatus.ValueBool())
	}
	settings := map[string]interface{}{
		"inputs":        inputs,
		"definitionRef": evaluateBranchProtectionDef,
		"displayName":   model.DisplayName.ValueString(),
	}
	if !model.RetryInterval.IsNull() && !model.RetryInterval.IsUnknown() {
		settings["retryInterval"] = int(model.RetryInterval.ValueInt64())
	}
	if v := model.LinkedVariableGroup.ValueString(); v != "" {
		settings["linkedVariableGroup"] = v
	}
	check := &pipelineschecksextras.CheckConfiguration{
		Type:     approvalAndCheckType.BranchProtection,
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
	return check
}

// flattenBranchControlFW copies a check configuration into the model. A value the
// configuration does not carry leaves the model's value alone (the issue excepted: no issue
// means none), and every computed value still
// unknown afterwards is resolved, so the model is always fully known.
func flattenBranchControlFW(model *branchControlModel, check *pipelineschecksextras.CheckConfiguration) error {
	if check.Id != nil {
		model.ID = types.StringValue(strconv.Itoa(*check.Id))
	}
	if check.Resource != nil {
		if check.Resource.Id != nil {
			model.TargetResourceID = types.StringValue(*check.Resource.Id)
		}
		if check.Resource.Type != nil {
			model.TargetResourceType = types.StringValue(*check.Resource.Type)
		}
		model.TargetResourceName = branchControlPrefer(branchControlOptionalString(check.Resource.Name), model.TargetResourceName)
	}
	if check.Type != nil {
		model.CheckTypeName = branchControlPrefer(branchControlOptionalString(check.Type.Name), model.CheckTypeName)
	}
	if check.Timeout != nil {
		model.Timeout = types.Int64Value(int64(*check.Timeout))
	}
	if check.Version != nil {
		model.Version = types.Int64Value(int64(*check.Version))
	}
	model.CreatedBy = branchControlPrefer(branchControlIdentityName(check.CreatedBy), model.CreatedBy)
	model.CreatedOn = branchControlPrefer(branchControlTimestamp(check.CreatedOn), model.CreatedOn)
	model.ModifiedBy = branchControlPrefer(branchControlIdentityName(check.ModifiedBy), model.ModifiedBy)
	model.ModifiedOn = branchControlPrefer(branchControlTimestamp(check.ModifiedOn), model.ModifiedOn)
	model.Issue = branchControlIssue(check.Issue)

	if check.Settings != nil {
		if err := flattenBranchControlSettings(model, check.Settings); err != nil {
			return err
		}
	}
	branchControlResolveUnknown(model)
	return nil
}

func flattenBranchControlSettings(model *branchControlModel, settings interface{}) error {
	settingsMap, err := settingsAsMap(settings)
	if err != nil {
		return fmt.Errorf("parsing settings: %w", err)
	}
	if v, ok := settingsMap["displayName"]; ok {
		model.DisplayName = types.StringValue(fmt.Sprintf("%v", v))
	}
	verify := false
	if inputs, ok := settingsMap["inputs"].(map[string]interface{}); ok {
		if v, ok := inputs["allowedBranches"]; ok {
			model.AllowedBranches = types.StringValue(fmt.Sprintf("%v", v))
		}
		if v, ok := inputs["ensureProtectionOfBranch"]; ok {
			verify, _ = strconv.ParseBool(fmt.Sprintf("%v", v)) //nolint:errcheck // API returns bool-like string; default false on parse failure is acceptable
		}
		// The unknown-status input only means something when protection is verified, and the
		// provider only sends it then: read it back only then, so state matches the plan.
		ignoreUnknown := false
		if v, ok := inputs["allowUnknownStatusBranch"]; ok && verify {
			ignoreUnknown, _ = strconv.ParseBool(fmt.Sprintf("%v", v)) //nolint:errcheck // API returns bool-like string; default false on parse failure is acceptable
		}
		model.VerifyBranchProtection = types.BoolValue(verify)
		model.IgnoreUnknownProtectionStatus = types.BoolValue(ignoreUnknown)
	}
	model.LinkedVariableGroup = types.StringNull()
	if v, ok := settingsMap["linkedVariableGroup"]; ok && v != nil && fmt.Sprintf("%v", v) != "" {
		model.LinkedVariableGroup = types.StringValue(fmt.Sprintf("%v", v))
	}
	model.RetryInterval = types.Int64Null()
	if v, ok := settingsMap["retryInterval"].(float64); ok {
		model.RetryInterval = types.Int64Value(int64(v))
	}
	if defRef, ok := settingsMap["definitionRef"].(map[string]interface{}); ok {
		if id, ok := defRef["id"].(string); ok && !strings.EqualFold(id, evaluateBranchProtectionDefId) {
			return fmt.Errorf("invalid definitionRef id: %s", id)
		}
	}
	return nil
}

// branchControlResolveUnknown turns every computed value a write left unknown into a known
// one: the default for the timeout, null for the rest.
func branchControlResolveUnknown(model *branchControlModel) {
	if model.Timeout.IsUnknown() {
		model.Timeout = types.Int64Value(branchControlDefaultTimeout)
	}
	if model.Version.IsUnknown() {
		model.Version = types.Int64Null()
	}
	for _, s := range []*types.String{&model.TargetResourceName, &model.CheckTypeName, &model.CreatedBy, &model.CreatedOn, &model.ModifiedBy, &model.ModifiedOn, &model.LinkedVariableGroup} {
		if s.IsUnknown() {
			*s = types.StringNull()
		}
	}
	if model.RetryInterval.IsUnknown() {
		model.RetryInterval = types.Int64Null()
	}
	if model.Issue.IsUnknown() {
		model.Issue = types.ObjectNull(branchControlIssueAttrTypes)
	}
}

// branchControlPrefer returns fresh when the service supplied it, else the value already held.
func branchControlPrefer(fresh, held types.String) types.String {
	if fresh.IsNull() {
		return held
	}
	return fresh
}

func branchControlOptionalString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// branchControlIdentityName returns the display name of an identity, or null when the
// service did not return one.
func branchControlIdentityName(ref *webapi.IdentityRef) types.String {
	if ref == nil || ref.DisplayName == nil {
		return types.StringNull()
	}
	return types.StringValue(*ref.DisplayName)
}

// branchControlTimestamp formats a service timestamp as RFC 3339 in UTC, or null when absent.
func branchControlTimestamp(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func branchControlIssue(issue *pipelineschecksextras.CheckIssue) types.Object {
	if issue == nil {
		return types.ObjectNull(branchControlIssueAttrTypes)
	}
	issueType := types.StringNull()
	if issue.Type != nil {
		issueType = types.StringValue(string(*issue.Type))
	}
	obj, diags := types.ObjectValue(branchControlIssueAttrTypes, map[string]attr.Value{
		"type":             issueType,
		"message":          branchControlOptionalString(issue.Message),
		"detailed_message": branchControlOptionalString(issue.DetailedMessage),
	})
	if diags.HasError() {
		return types.ObjectNull(branchControlIssueAttrTypes)
	}
	return obj
}

// branchControlWriteComplete reports whether a check configuration carries what state is
// built from: an id, its settings, and a version of at least minVersion.
func branchControlWriteComplete(check *pipelineschecksextras.CheckConfiguration, minVersion int) bool {
	return check != nil && check.Id != nil && check.Settings != nil && check.Version != nil && *check.Version >= minVersion
}

// branchControlAfterWrite returns the configuration to build state from after a write. The
// write's own response is used when it is complete; the service can still serve the previous
// revision for a few seconds after a write, so otherwise the read is repeated, bounded and
// context-aware, until it reflects the write (a version of at least minVersion).
func branchControlAfterWrite(ctx context.Context, c *client.AggregatedClient, projectID string, written *pipelineschecksextras.CheckConfiguration, minVersion int) (*pipelineschecksextras.CheckConfiguration, error) {
	if branchControlWriteComplete(written, minVersion) {
		return written, nil
	}
	if written == nil || written.Id == nil {
		return nil, fmt.Errorf("the service returned no check configuration id for the write")
	}
	check, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("check configuration %d to reach version %d", *written.Id, minVersion),
		Timeout:  branchControlSettleTimeout,
		Interval: branchControlSettleInterval,
	}, func(context.Context) (*pipelineschecksextras.CheckConfiguration, bool, error) {
		check, notFound, err := readCheckFromAPI(ctx, c, projectID, *written.Id)
		if err != nil {
			return nil, false, err
		}
		return check, !notFound && branchControlWriteComplete(check, minVersion), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("check configuration %d did not reach version %d within %s of the write", *written.Id, minVersion, t.Timeout)
		})
	}
	return check, nil
}
