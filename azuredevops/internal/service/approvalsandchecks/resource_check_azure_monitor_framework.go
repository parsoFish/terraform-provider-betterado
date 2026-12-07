package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

// azureMonitorCheckDefinition is the server task the Query Azure Monitor alerts check runs,
// as the checks page of the service names it.
var azureMonitorCheckDefinition = taskCheckDefinitionRef{
	ID:      "99a72e7f-25e4-4576-bf38-22a42b995ed8",
	Name:    "AzureMonitor",
	Version: "1.280.0",
}

const (
	azureMonitorCheckFilterResource  = "resource"
	azureMonitorCheckFilterAlertRule = "alertrule"
	azureMonitorCheckFilterNone      = "none"
	azureMonitorCheckDefaultRange    = "1h"
)

var (
	azureMonitorCheckFilterTypes   = []string{azureMonitorCheckFilterResource, azureMonitorCheckFilterAlertRule, azureMonitorCheckFilterNone}
	azureMonitorCheckSeverities    = []string{"Sev0", "Sev1", "Sev2", "Sev3", "Sev4"}
	azureMonitorCheckTimeRanges    = []string{"1h", "1d", "7d", "30d"}
	azureMonitorCheckAlertStates   = []string{"New", "Acknowledged", "Closed"}
	azureMonitorCheckConditions    = []string{"Fired", "Resolved"}
	azureMonitorCheckDefaultStates = []string{"Acknowledged", "New"}
	azureMonitorCheckDefaultConds  = []string{"Fired"}
)

var (
	_ resource.Resource                   = (*AzureMonitorCheckResource)(nil)
	_ resource.ResourceWithConfigure      = (*AzureMonitorCheckResource)(nil)
	_ resource.ResourceWithImportState    = (*AzureMonitorCheckResource)(nil)
	_ resource.ResourceWithValidateConfig = (*AzureMonitorCheckResource)(nil)
)

// AzureMonitorCheckResource manages a Query Azure Monitor alerts check: betterado_check_azure_monitor.
type AzureMonitorCheckResource struct {
	client *client.AggregatedClient
}

// NewAzureMonitorCheckResource returns the betterado_check_azure_monitor resource.
func NewAzureMonitorCheckResource() resource.Resource {
	return &AzureMonitorCheckResource{}
}

type azureMonitorCheckModel struct {
	ID                       types.String `tfsdk:"id"`
	ProjectID                types.String `tfsdk:"project_id"`
	TargetResourceID         types.String `tfsdk:"target_resource_id"`
	TargetResourceType       types.String `tfsdk:"target_resource_type"`
	DisplayName              types.String `tfsdk:"display_name"`
	AzureServiceConnectionID types.String `tfsdk:"azure_service_connection_id"`
	ResourceGroupName        types.String `tfsdk:"resource_group_name"`
	FilterType               types.String `tfsdk:"filter_type"`
	FilterResource           types.String `tfsdk:"filter_resource"`
	FilterAlertRule          types.String `tfsdk:"filter_alert_rule"`
	Severity                 types.Set    `tfsdk:"severity"`
	TimeRange                types.String `tfsdk:"time_range"`
	AlertState               types.Set    `tfsdk:"alert_state"`
	MonitorCondition         types.Set    `tfsdk:"monitor_condition"`
	VariableGroupName        types.String `tfsdk:"variable_group_name"`
	RetryInterval            types.Int64  `tfsdk:"retry_interval"`
	Timeout                  types.Int64  `tfsdk:"timeout"`
	Version                  types.Int64  `tfsdk:"version"`
}

// azureMonitorCheckSetDefault is a default for a set of strings.
type azureMonitorCheckSetDefault struct{ values []string }

func azureMonitorCheckStringSet(values []string) defaults.Set {
	return azureMonitorCheckSetDefault{values: values}
}

func (d azureMonitorCheckSetDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.values)
}

func (d azureMonitorCheckSetDefault) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (d azureMonitorCheckSetDefault) DefaultSet(_ context.Context, _ defaults.SetRequest, resp *defaults.SetResponse) {
	resp.PlanValue = azureMonitorCheckSetOf(d.values)
}

func azureMonitorCheckSetOf(values []string) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

func (r *AzureMonitorCheckResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_check_azure_monitor"
}

func (r *AzureMonitorCheckResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *AzureMonitorCheckResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	oneOfSet := func(allowed []string) []validator.Set {
		return []validator.Set{
			setvalidator.SizeAtLeast(1),
			setvalidator.ValueStringsAre(stringvalidator.OneOf(allowed...)),
		}
	}
	attrs := taskCheckTypedResourceAttributes()
	attrs["azure_service_connection_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The id of the Azure Resource Manager service connection the check queries Azure Monitor with.",
		Validators:  nonEmpty,
	}
	attrs["resource_group_name"] = schema.StringAttribute{
		Required:    true,
		Description: "The Azure resource group whose alerts are queried.",
		Validators:  nonEmpty,
	}
	attrs["filter_type"] = schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Default:     staticCheckString(azureMonitorCheckFilterNone),
		Description: "What the alerts are filtered by: `resource`, `alertrule` or `none`. Defaults to `none`.",
		Validators:  []validator.String{stringvalidator.OneOf(azureMonitorCheckFilterTypes...)},
	}
	attrs["filter_resource"] = schema.StringAttribute{
		Optional:    true,
		Description: "The Azure resource whose alerts are queried. Required when `filter_type` is `resource`, not allowed otherwise.",
	}
	attrs["filter_alert_rule"] = schema.StringAttribute{
		Optional:    true,
		Description: "The alert rule whose alerts are queried. Required when `filter_type` is `alertrule`, not allowed otherwise.",
	}
	attrs["severity"] = schema.SetAttribute{
		Optional:    true,
		Computed:    true,
		ElementType: types.StringType,
		Default:     azureMonitorCheckStringSet(azureMonitorCheckSeverities),
		Description: "The alert severities that fail the check, from `Sev0` to `Sev4`. Defaults to all of them.",
		Validators:  oneOfSet(azureMonitorCheckSeverities),
	}
	attrs["time_range"] = schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Default:     staticCheckString(azureMonitorCheckDefaultRange),
		Description: "How far back alerts are queried: `1h`, `1d`, `7d` or `30d`. Defaults to `1h`.",
		Validators:  []validator.String{stringvalidator.OneOf(azureMonitorCheckTimeRanges...)},
	}
	attrs["alert_state"] = schema.SetAttribute{
		Optional:    true,
		Computed:    true,
		ElementType: types.StringType,
		Default:     azureMonitorCheckStringSet(azureMonitorCheckDefaultStates),
		Description: "The alert states that fail the check: `New`, `Acknowledged` or `Closed`. Defaults to `Acknowledged` and `New`.",
		Validators:  oneOfSet(azureMonitorCheckAlertStates),
	}
	attrs["monitor_condition"] = schema.SetAttribute{
		Optional:    true,
		Computed:    true,
		ElementType: types.StringType,
		Default:     azureMonitorCheckStringSet(azureMonitorCheckDefaultConds),
		Description: "The monitor conditions that fail the check: `Fired` or `Resolved`. Defaults to `Fired`.",
		Validators:  oneOfSet(azureMonitorCheckConditions),
	}
	resp.Schema = schema.Schema{
		Description: "Manages a Query Azure Monitor alerts check on a pipeline resource: the check passes when Azure Monitor holds no matching alert.",
		Attributes:  attrs,
	}
}

func (r *AzureMonitorCheckResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m azureMonitorCheckModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, p := range azureMonitorCheckValidate(&m) {
		resp.Diagnostics.AddAttributeError(path.Root(p.attr), p.summary, p.detail)
	}
}

// azureMonitorCheckValidate returns the configuration errors that can be decided from known
// values: the filter attribute that matches filter_type is required and the other is not allowed.
func azureMonitorCheckValidate(m *azureMonitorCheckModel) []taskCheckProblem {
	if m.FilterType.IsUnknown() {
		return nil
	}
	filter := azureMonitorCheckFilterNone
	if !m.FilterType.IsNull() {
		filter = m.FilterType.ValueString()
	}
	set := func(v types.String) bool { return !v.IsNull() && (v.IsUnknown() || v.ValueString() != "") }
	missing := func(v types.String) bool { return v.IsNull() || (!v.IsUnknown() && v.ValueString() == "") }
	var problems []taskCheckProblem
	switch filter {
	case azureMonitorCheckFilterResource:
		if missing(m.FilterResource) {
			problems = append(problems, taskCheckProblem{"filter_resource", "Missing filter_resource", `filter_resource is required when filter_type is "resource".`})
		}
		if set(m.FilterAlertRule) {
			problems = append(problems, taskCheckProblem{"filter_alert_rule", "Invalid filter_alert_rule", `filter_alert_rule is only allowed when filter_type is "alertrule".`})
		}
	case azureMonitorCheckFilterAlertRule:
		if missing(m.FilterAlertRule) {
			problems = append(problems, taskCheckProblem{"filter_alert_rule", "Missing filter_alert_rule", `filter_alert_rule is required when filter_type is "alertrule".`})
		}
		if set(m.FilterResource) {
			problems = append(problems, taskCheckProblem{"filter_resource", "Invalid filter_resource", `filter_resource is only allowed when filter_type is "resource".`})
		}
	default:
		if set(m.FilterResource) {
			problems = append(problems, taskCheckProblem{"filter_resource", "Invalid filter_resource", `filter_resource is only allowed when filter_type is "resource".`})
		}
		if set(m.FilterAlertRule) {
			problems = append(problems, taskCheckProblem{"filter_alert_rule", "Invalid filter_alert_rule", `filter_alert_rule is only allowed when filter_type is "alertrule".`})
		}
	}
	return problems
}

func (r *AzureMonitorCheckResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan azureMonitorCheckModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AzureMonitorCheckResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state azureMonitorCheckModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.Version = state.Version
	resp.Diagnostics.Append(r.write(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AzureMonitorCheckResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state azureMonitorCheckModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid check ID", err.Error())
		return
	}
	check, notFound, err := taskCheckRead(ctx, r.client.PipelinesChecksClientExtras, state.ProjectID.ValueString(), id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading Azure Monitor check", err.Error())
		return
	}
	if notFound {
		resp.State.RemoveResource(ctx)
		return
	}
	if err := flattenAzureMonitorCheck(&state, check); err != nil {
		resp.Diagnostics.AddError("Error reading Azure Monitor check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AzureMonitorCheckResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state azureMonitorCheckModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid check ID", err.Error())
		return
	}
	if err := taskCheckDelete(ctx, r.client.PipelinesChecksClientExtras, state.ProjectID.ValueString(), id); err != nil {
		resp.Diagnostics.AddError("Error deleting Azure Monitor check", err.Error())
	}
}

func (r *AzureMonitorCheckResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importCheckState(ctx, req, resp)
}

func (r *AzureMonitorCheckResource) write(ctx context.Context, plan *azureMonitorCheckModel) diag.Diagnostics {
	var diags diag.Diagnostics
	check, err := expandAzureMonitorCheck(ctx, plan)
	if err != nil {
		diags.AddError("Invalid Azure Monitor check configuration", err.Error())
		return diags
	}
	written, err := taskCheckWrite(ctx, r.client.PipelinesChecksClientExtras, plan.ProjectID.ValueString(), check, taskCheckDefaultPoller())
	if err != nil {
		diags.AddError("Error writing Azure Monitor check", err.Error())
		return diags
	}
	if err := flattenAzureMonitorCheck(plan, written); err != nil {
		diags.AddError("Error reading Azure Monitor check", err.Error())
	}
	return diags
}

// azureMonitorCheckSetValues lists the strings of a set; a null or unknown set is empty.
func azureMonitorCheckSetValues(ctx context.Context, s types.Set) ([]string, error) {
	if s.IsNull() || s.IsUnknown() {
		return nil, nil
	}
	var out []string
	if d := s.ElementsAs(ctx, &out, false); d.HasError() {
		return nil, fmt.Errorf("%s", d.Errors()[0].Detail())
	}
	return out, nil
}

func expandAzureMonitorCheck(ctx context.Context, m *azureMonitorCheckModel) (*pipelineschecksextras.CheckConfiguration, error) {
	severity, err := azureMonitorCheckSetValues(ctx, m.Severity)
	if err != nil {
		return nil, fmt.Errorf("severity: %w", err)
	}
	states, err := azureMonitorCheckSetValues(ctx, m.AlertState)
	if err != nil {
		return nil, fmt.Errorf("alert_state: %w", err)
	}
	conditions, err := azureMonitorCheckSetValues(ctx, m.MonitorCondition)
	if err != nil {
		return nil, fmt.Errorf("monitor_condition: %w", err)
	}
	filter := m.FilterType.ValueString()
	if filter == "" {
		filter = azureMonitorCheckFilterNone
	}
	timeRange := m.TimeRange.ValueString()
	if timeRange == "" {
		timeRange = azureMonitorCheckDefaultRange
	}
	inputs := map[string]string{
		"connectedServiceNameARM": m.AzureServiceConnectionID.ValueString(),
		"ResourceGroupName":       m.ResourceGroupName.ValueString(),
		"filterType":              filter,
		"severity":                taskCheckJoinSorted(severity),
		"timeRange":               timeRange,
		"alertState":              taskCheckJoinSorted(states),
		"monitorCondition":        taskCheckJoinSorted(conditions),
	}
	switch filter {
	case azureMonitorCheckFilterResource:
		taskCheckSetInput(inputs, "resource", m.FilterResource)
	case azureMonitorCheckFilterAlertRule:
		taskCheckSetInput(inputs, "alertRule", m.FilterAlertRule)
	}
	env := taskCheckEnvelope{
		ID:                 m.ID.ValueString(),
		TargetResourceID:   m.TargetResourceID.ValueString(),
		TargetResourceType: m.TargetResourceType.ValueString(),
		Timeout:            m.Timeout.ValueInt64(),
		Version:            m.Version.ValueInt64(),
	}
	return taskCheckBuildConfiguration(env, taskCheckSettings{
		DisplayName:         m.DisplayName.ValueString(),
		Definition:          azureMonitorCheckDefinition,
		Inputs:              inputs,
		RetryInterval:       taskCheckRetryPtr(m.RetryInterval),
		LinkedVariableGroup: taskCheckPtrString(m.VariableGroupName),
	})
}

// azureMonitorCheckListInput is a multi-select input as a set, falling back to def when the
// service returned none.
func azureMonitorCheckListInput(inputs map[string]string, key string, def []string) types.Set {
	values := taskCheckSplitList(inputs[key])
	if len(values) == 0 {
		values = def
	}
	return azureMonitorCheckSetOf(values)
}

func flattenAzureMonitorCheck(m *azureMonitorCheckModel, check *pipelineschecksextras.CheckConfiguration) error {
	env := taskCheckEnvelope{}
	if err := taskCheckApplyEnvelope(&env, check); err != nil {
		return err
	}
	settings, err := taskCheckDecodeSettings(check)
	if err != nil {
		return err
	}
	m.ID = types.StringValue(env.ID)
	m.TargetResourceID = types.StringValue(env.TargetResourceID)
	m.TargetResourceType = types.StringValue(env.TargetResourceType)
	m.Timeout = types.Int64Value(env.Timeout)
	m.Version = types.Int64Value(env.Version)
	m.DisplayName = types.StringValue(settings.DisplayName)
	m.VariableGroupName = taskCheckVariableGroupValue(settings.LinkedVariableGroup)
	m.RetryInterval = taskCheckRetryValue(settings.RetryInterval)

	in := settings.Inputs
	m.AzureServiceConnectionID = types.StringValue(in["connectedServiceNameARM"])
	m.ResourceGroupName = types.StringValue(in["ResourceGroupName"])
	m.FilterType = types.StringValue(taskCheckStringOrDefault(in, "filterType", azureMonitorCheckFilterNone))
	m.FilterResource = taskCheckOptionalString(in, "resource")
	m.FilterAlertRule = taskCheckOptionalString(in, "alertRule")
	m.TimeRange = types.StringValue(taskCheckStringOrDefault(in, "timeRange", azureMonitorCheckDefaultRange))
	m.Severity = azureMonitorCheckListInput(in, "severity", azureMonitorCheckSeverities)
	m.AlertState = azureMonitorCheckListInput(in, "alertState", azureMonitorCheckDefaultStates)
	m.MonitorCondition = azureMonitorCheckListInput(in, "monitorCondition", azureMonitorCheckDefaultConds)
	return nil
}
