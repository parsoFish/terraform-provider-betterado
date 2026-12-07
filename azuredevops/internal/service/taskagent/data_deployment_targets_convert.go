package taskagent

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

var deploymentTargetsNonBlankPattern = regexp.MustCompile(`\S`)

// deploymentTargetsDataModel is the tfsdk model of betterado_deployment_targets.
type deploymentTargetsDataModel struct {
	ID                types.String           `tfsdk:"id"`
	ProjectID         types.String           `tfsdk:"project_id"`
	DeploymentGroupID types.Int64            `tfsdk:"deployment_group_id"`
	Tags              types.Set              `tfsdk:"tags"`
	Name              types.String           `tfsdk:"name"`
	PartialNameMatch  types.Bool             `tfsdk:"partial_name_match"`
	AgentStatus       types.String           `tfsdk:"agent_status"`
	AgentJobResult    types.String           `tfsdk:"agent_job_result"`
	Enabled           types.Bool             `tfsdk:"enabled"`
	Expand            types.String           `tfsdk:"expand"`
	PropertyFilters   types.List             `tfsdk:"property_filters"`
	Targets           []deploymentTargetItem `tfsdk:"targets"`
}

// deploymentTargetItem is one entry of the targets list.
type deploymentTargetItem struct {
	ID                 types.Int64  `tfsdk:"id"`
	AgentID            types.Int64  `tfsdk:"agent_id"`
	Name               types.String `tfsdk:"name"`
	Enabled            types.Bool   `tfsdk:"enabled"`
	Status             types.String `tfsdk:"status"`
	OsDescription      types.String `tfsdk:"os_description"`
	AgentVersion       types.String `tfsdk:"agent_version"`
	ProvisioningState  types.String `tfsdk:"provisioning_state"`
	LastJobResult      types.String `tfsdk:"last_job_result"`
	Tags               types.Set    `tfsdk:"tags"`
	Properties         types.Map    `tfsdk:"properties"`
	SystemCapabilities types.Map    `tfsdk:"system_capabilities"`
	UserCapabilities   types.Map    `tfsdk:"user_capabilities"`
}

// deploymentTargetsExpandArgs turns the configured filters into the SDK arguments.
// Only a filter that is set is sent; the first page carries no continuation token.
func deploymentTargetsExpandArgs(ctx context.Context, model deploymentTargetsDataModel) (taskagent.GetDeploymentTargetsArgs, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := model.ProjectID.ValueString()
	groupID := int(model.DeploymentGroupID.ValueInt64())
	args := taskagent.GetDeploymentTargetsArgs{Project: &projectID, DeploymentGroupId: &groupID}

	if !model.Tags.IsNull() && !model.Tags.IsUnknown() {
		var tags []string
		diags.Append(model.Tags.ElementsAs(ctx, &tags, false)...)
		sort.Strings(tags)
		args.Tags = &tags
	}
	if !model.PropertyFilters.IsNull() && !model.PropertyFilters.IsUnknown() {
		var filters []string
		diags.Append(model.PropertyFilters.ElementsAs(ctx, &filters, false)...)
		args.PropertyFilters = &filters
	}
	if v := model.Name; !v.IsNull() && !v.IsUnknown() {
		s := v.ValueString()
		args.Name = &s
	}
	if v := model.PartialNameMatch; !v.IsNull() && !v.IsUnknown() {
		b := v.ValueBool()
		args.PartialNameMatch = &b
	}
	if v := model.Enabled; !v.IsNull() && !v.IsUnknown() {
		b := v.ValueBool()
		args.Enabled = &b
	}
	if v := model.AgentStatus; !v.IsNull() && !v.IsUnknown() {
		s := taskagent.TaskAgentStatusFilter(v.ValueString())
		args.AgentStatus = &s
	}
	if v := model.AgentJobResult; !v.IsNull() && !v.IsUnknown() {
		s := taskagent.TaskAgentJobResultFilter(v.ValueString())
		args.AgentJobResult = &s
	}
	if v := model.Expand; !v.IsNull() && !v.IsUnknown() {
		s := taskagent.DeploymentTargetExpands(v.ValueString())
		args.Expand = &s
	}
	return args, diags
}

func flattenDeploymentTargets(ctx context.Context, machines []taskagent.DeploymentMachine) ([]deploymentTargetItem, diag.Diagnostics) {
	var diags diag.Diagnostics
	items := make([]deploymentTargetItem, 0, len(machines))
	for _, machine := range machines {
		item, d := flattenDeploymentTarget(ctx, machine)
		diags.Append(d...)
		items = append(items, item)
	}
	return items, diags
}

func flattenDeploymentTarget(ctx context.Context, machine taskagent.DeploymentMachine) (deploymentTargetItem, diag.Diagnostics) {
	var diags diag.Diagnostics
	item := deploymentTargetItem{
		ID:                 types.Int64Null(),
		AgentID:            types.Int64Null(),
		Name:               types.StringNull(),
		Enabled:            types.BoolNull(),
		Status:             types.StringNull(),
		OsDescription:      types.StringNull(),
		AgentVersion:       types.StringNull(),
		ProvisioningState:  types.StringNull(),
		LastJobResult:      types.StringNull(),
		Properties:         types.MapNull(types.StringType),
		SystemCapabilities: types.MapNull(types.StringType),
		UserCapabilities:   types.MapNull(types.StringType),
	}
	if machine.Id != nil {
		item.ID = types.Int64Value(int64(*machine.Id))
	}

	tags := []string{}
	if machine.Tags != nil {
		tags = *machine.Tags
	}
	tagSet, d := types.SetValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)
	item.Tags = tagSet

	if props := deploymentTargetPropertyStrings(machine.Properties); props != nil {
		m, d := types.MapValueFrom(ctx, types.StringType, props)
		diags.Append(d...)
		item.Properties = m
	}

	agent := machine.Agent
	if agent == nil {
		return item, diags
	}
	if agent.Id != nil {
		item.AgentID = types.Int64Value(int64(*agent.Id))
	}
	if agent.Name != nil {
		item.Name = types.StringValue(*agent.Name)
	}
	if agent.Enabled != nil {
		item.Enabled = types.BoolValue(*agent.Enabled)
	}
	if agent.Status != nil {
		item.Status = types.StringValue(string(*agent.Status))
	}
	if agent.OsDescription != nil {
		item.OsDescription = types.StringValue(*agent.OsDescription)
	}
	if agent.Version != nil {
		item.AgentVersion = types.StringValue(*agent.Version)
	}
	if agent.ProvisioningState != nil {
		item.ProvisioningState = types.StringValue(*agent.ProvisioningState)
	}
	if agent.LastCompletedRequest != nil && agent.LastCompletedRequest.Result != nil {
		item.LastJobResult = types.StringValue(string(*agent.LastCompletedRequest.Result))
	}
	if agent.SystemCapabilities != nil {
		m, d := types.MapValueFrom(ctx, types.StringType, *agent.SystemCapabilities)
		diags.Append(d...)
		item.SystemCapabilities = m
	}
	if agent.UserCapabilities != nil {
		m, d := types.MapValueFrom(ctx, types.StringType, *agent.UserCapabilities)
		diags.Append(d...)
		item.UserCapabilities = m
	}
	return item, diags
}

// deploymentTargetPropertyStrings reads an Azure DevOps PropertiesCollection
// ({"$type":..., "$count":n, "<key>": {"$type":..., "$value":...}}) into plain
// strings. It returns nil when the target carries no properties.
func deploymentTargetPropertyStrings(raw interface{}) map[string]string {
	collection, ok := raw.(map[string]interface{})
	if !ok {
		return nil
	}
	out := map[string]string{}
	for key, value := range collection {
		if strings.HasPrefix(key, "$") {
			continue
		}
		if typed, isTyped := value.(map[string]interface{}); isTyped {
			if inner, has := typed["$value"]; has {
				out[key] = fmt.Sprint(inner)
				continue
			}
		}
		out[key] = fmt.Sprint(value)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// deploymentTargetsRequiresNameValidator rejects partial_name_match without name.
type deploymentTargetsRequiresNameValidator struct{}

func (deploymentTargetsRequiresNameValidator) Description(_ context.Context) string {
	return "partial_name_match requires name"
}

func (v deploymentTargetsRequiresNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (deploymentTargetsRequiresNameValidator) ValidateBool(ctx context.Context, req validator.BoolRequest, resp *validator.BoolResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var name types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &name)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if name.IsNull() {
		resp.Diagnostics.AddAttributeError(req.Path, "partial_name_match requires name",
			"partial_name_match only changes how name is matched; set name as well.")
	}
}
