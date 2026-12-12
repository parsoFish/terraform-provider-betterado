package approvalsandchecks

import (
	"context"
	"fmt"
	"regexp"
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

// businessHoursDefaultTimeout is the timeout, in minutes, the service applies to a check
// created without one.
const businessHoursDefaultTimeout = 1440

// businessHoursTimeoutMax is the largest timeout the API accepts (a 32-bit signed integer).
const businessHoursTimeoutMax = 2147483647

// businessHoursNotBlankPattern matches a string with at least one non-space character.
var businessHoursNotBlankPattern = regexp.MustCompile(`\S`)

// businessHoursTargetTypes are the resource types a check can be attached to.
var businessHoursTargetTypes = []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}

// businessHoursSettleTimeout and businessHoursSettleInterval bound how long a write waits for
// the service to serve the configuration it just stored when the write's own response is
// incomplete. They are variables so the unit tests can shorten them.
var (
	businessHoursSettleTimeout  time.Duration // zero: the retry package's default
	businessHoursSettleInterval time.Duration // zero: the retry package's default
)

// businessHoursModel is the Terraform model shared by the business hours check resource and
// data source.
type businessHoursModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	TargetResourceID    types.String `tfsdk:"target_resource_id"`
	TargetResourceType  types.String `tfsdk:"target_resource_type"`
	TargetResourceName  types.String `tfsdk:"target_resource_name"`
	CheckTypeName       types.String `tfsdk:"check_type_name"`
	DisplayName         types.String `tfsdk:"display_name"`
	TimeZone            types.String `tfsdk:"time_zone"`
	StartTime           types.String `tfsdk:"start_time"`
	EndTime             types.String `tfsdk:"end_time"`
	Monday              types.Bool   `tfsdk:"monday"`
	Tuesday             types.Bool   `tfsdk:"tuesday"`
	Wednesday           types.Bool   `tfsdk:"wednesday"`
	Thursday            types.Bool   `tfsdk:"thursday"`
	Friday              types.Bool   `tfsdk:"friday"`
	Saturday            types.Bool   `tfsdk:"saturday"`
	Sunday              types.Bool   `tfsdk:"sunday"`
	LinkedVariableGroup types.String `tfsdk:"linked_variable_group"`
	RetryInterval       types.Int64  `tfsdk:"retry_interval"`
	Timeout             types.Int64  `tfsdk:"timeout"`
	Version             types.Int64  `tfsdk:"version"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedOn           types.String `tfsdk:"created_on"`
	ModifiedBy          types.String `tfsdk:"modified_by"`
	ModifiedOn          types.String `tfsdk:"modified_on"`
	Issue               types.Object `tfsdk:"issue"`
}

// businessHoursIssueAttrTypes is the attribute type map of the issue object.
var businessHoursIssueAttrTypes = map[string]attr.Type{
	"type":             types.StringType,
	"message":          types.StringType,
	"detailed_message": types.StringType,
}

// businessHoursDayNames lists the weekday names in the order the service expects them.
var businessHoursDayNames = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// businessHoursDayFlags returns the model's weekday attributes in businessHoursDayNames order.
func businessHoursDayFlags(model *businessHoursModel) []*types.Bool {
	return []*types.Bool{&model.Monday, &model.Tuesday, &model.Wednesday, &model.Thursday, &model.Friday, &model.Saturday, &model.Sunday}
}

func expandBusinessHoursFW(model *businessHoursModel) *pipelineschecksextras.CheckConfiguration {
	checkID := 0
	if !model.ID.IsNull() && !model.ID.IsUnknown() && model.ID.ValueString() != "" {
		checkID, _ = strconv.Atoi(model.ID.ValueString()) //nolint:errcheck // ID was written as an integer by the provider; cannot fail
	}
	version := int(model.Version.ValueInt64())
	timeout := int(model.Timeout.ValueInt64())
	if timeout == 0 {
		timeout = businessHoursDefaultTimeout
	}
	var days []string
	for i, flag := range businessHoursDayFlags(model) {
		if flag.ValueBool() {
			days = append(days, businessHoursDayNames[i])
		}
	}
	inputs := map[string]interface{}{
		"businessDays": strings.Join(days, ", "),
		"startTime":    model.StartTime.ValueString(),
		"endTime":      model.EndTime.ValueString(),
		"timeZone":     model.TimeZone.ValueString(),
	}
	settings := map[string]interface{}{
		"inputs":        inputs,
		"definitionRef": evaluateBusinessHoursDef,
		"displayName":   model.DisplayName.ValueString(),
	}
	if !model.RetryInterval.IsNull() && !model.RetryInterval.IsUnknown() {
		settings["retryInterval"] = int(model.RetryInterval.ValueInt64())
	}
	if v := model.LinkedVariableGroup.ValueString(); v != "" {
		settings["linkedVariableGroup"] = v
	}
	check := &pipelineschecksextras.CheckConfiguration{
		Type:     approvalAndCheckType.BusinessHours,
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

// flattenBusinessHoursFW copies a check configuration into the model. A value the
// configuration does not carry leaves the model's value alone (the issue excepted: no issue
// means none), and every computed value still unknown afterwards is resolved, so the model is
// always fully known.
func flattenBusinessHoursFW(model *businessHoursModel, check *pipelineschecksextras.CheckConfiguration) error {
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
		model.TargetResourceName = businessHoursPrefer(businessHoursOptionalString(check.Resource.Name), model.TargetResourceName)
	}
	if check.Type != nil {
		model.CheckTypeName = businessHoursPrefer(businessHoursOptionalString(check.Type.Name), model.CheckTypeName)
	}
	if check.Timeout != nil {
		model.Timeout = types.Int64Value(int64(*check.Timeout))
	}
	if check.Version != nil {
		model.Version = types.Int64Value(int64(*check.Version))
	}
	model.CreatedBy = businessHoursPrefer(businessHoursIdentityName(check.CreatedBy), model.CreatedBy)
	model.CreatedOn = businessHoursPrefer(businessHoursTimestamp(check.CreatedOn), model.CreatedOn)
	model.ModifiedBy = businessHoursPrefer(businessHoursIdentityName(check.ModifiedBy), model.ModifiedBy)
	model.ModifiedOn = businessHoursPrefer(businessHoursTimestamp(check.ModifiedOn), model.ModifiedOn)
	model.Issue = businessHoursIssue(check.Issue)

	if check.Settings != nil {
		if err := flattenBusinessHoursSettings(model, check.Settings); err != nil {
			return err
		}
	}
	businessHoursResolveUnknown(model)
	return nil
}

func flattenBusinessHoursSettings(model *businessHoursModel, settings interface{}) error {
	settingsMap, err := settingsAsMap(settings)
	if err != nil {
		return fmt.Errorf("parsing settings: %w", err)
	}
	if v, ok := settingsMap["displayName"]; ok {
		model.DisplayName = types.StringValue(fmt.Sprintf("%v", v))
	}
	if inputs, ok := settingsMap["inputs"].(map[string]interface{}); ok {
		if v, ok := inputs["timeZone"]; ok {
			model.TimeZone = types.StringValue(fmt.Sprintf("%v", v))
		}
		if v, ok := inputs["startTime"]; ok {
			model.StartTime = types.StringValue(fmt.Sprintf("%v", v))
		}
		if v, ok := inputs["endTime"]; ok {
			model.EndTime = types.StringValue(fmt.Sprintf("%v", v))
		}
		if businessDaysRaw, ok := inputs["businessDays"]; ok {
			businessDays := fmt.Sprintf("%v", businessDaysRaw)
			for i, flag := range businessHoursDayFlags(model) {
				*flag = types.BoolValue(strings.Contains(businessDays, businessHoursDayNames[i]))
			}
		}
	}
	model.LinkedVariableGroup = types.StringNull()
	if v, ok := settingsMap["linkedVariableGroup"]; ok && v != nil && fmt.Sprintf("%v", v) != "" {
		model.LinkedVariableGroup = types.StringValue(fmt.Sprintf("%v", v))
	}
	model.RetryInterval = types.Int64Null()
	if v, ok := settingsMap["retryInterval"].(float64); ok {
		model.RetryInterval = types.Int64Value(int64(v))
	}
	return nil
}

// businessHoursResolveUnknown turns every computed value a write left unknown into a known
// one: the default for the timeout, null for the rest.
func businessHoursResolveUnknown(model *businessHoursModel) {
	if model.Timeout.IsUnknown() {
		model.Timeout = types.Int64Value(businessHoursDefaultTimeout)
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
		model.Issue = types.ObjectNull(businessHoursIssueAttrTypes)
	}
}

// businessHoursPrefer returns fresh when the service supplied it, else the value already held.
func businessHoursPrefer(fresh, held types.String) types.String {
	if fresh.IsNull() {
		return held
	}
	return fresh
}

func businessHoursOptionalString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// businessHoursIdentityName returns the display name of an identity, or null when the
// service did not return one.
func businessHoursIdentityName(ref *webapi.IdentityRef) types.String {
	if ref == nil || ref.DisplayName == nil {
		return types.StringNull()
	}
	return types.StringValue(*ref.DisplayName)
}

// businessHoursTimestamp formats a service timestamp as RFC 3339 in UTC, or null when absent.
func businessHoursTimestamp(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func businessHoursIssue(issue *pipelineschecksextras.CheckIssue) types.Object {
	if issue == nil {
		return types.ObjectNull(businessHoursIssueAttrTypes)
	}
	issueType := types.StringNull()
	if issue.Type != nil {
		issueType = types.StringValue(string(*issue.Type))
	}
	obj, diags := types.ObjectValue(businessHoursIssueAttrTypes, map[string]attr.Value{
		"type":             issueType,
		"message":          businessHoursOptionalString(issue.Message),
		"detailed_message": businessHoursOptionalString(issue.DetailedMessage),
	})
	if diags.HasError() {
		return types.ObjectNull(businessHoursIssueAttrTypes)
	}
	return obj
}

// businessHoursWriteComplete reports whether a check configuration carries what state is
// built from: an id, its settings, and a version of at least minVersion.
func businessHoursWriteComplete(check *pipelineschecksextras.CheckConfiguration, minVersion int) bool {
	return check != nil && check.Id != nil && check.Settings != nil && check.Version != nil && *check.Version >= minVersion
}

// businessHoursAfterWrite returns the configuration to build state from after a write. The
// write's own response is used when it is complete; the service can still serve the previous
// revision for a few seconds after a write, so otherwise the read is repeated, bounded and
// context-aware, until it reflects the write (a version of at least minVersion).
func businessHoursAfterWrite(ctx context.Context, c *client.AggregatedClient, projectID string, written *pipelineschecksextras.CheckConfiguration, minVersion int) (*pipelineschecksextras.CheckConfiguration, error) {
	if businessHoursWriteComplete(written, minVersion) {
		return written, nil
	}
	if written == nil || written.Id == nil {
		return nil, fmt.Errorf("the service returned no check configuration id for the write")
	}
	check, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("check configuration %d to reach version %d", *written.Id, minVersion),
		Timeout:  businessHoursSettleTimeout,
		Interval: businessHoursSettleInterval,
	}, func(context.Context) (*pipelineschecksextras.CheckConfiguration, bool, error) {
		check, notFound, err := readCheckFromAPI(ctx, c, projectID, *written.Id)
		if err != nil {
			return nil, false, err
		}
		return check, !notFound && businessHoursWriteComplete(check, minVersion), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("check configuration %d did not reach version %d within %s of the write", *written.Id, minVersion, t.Timeout)
		})
	}
	return check, nil
}
