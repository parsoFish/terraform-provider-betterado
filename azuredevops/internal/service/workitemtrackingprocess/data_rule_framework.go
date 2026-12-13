package workitemtrackingprocess

// data_rule_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_rule data source (one rule of a work item
// type, system rules included).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &ruleDataSource{}
	_ datasource.DataSourceWithConfigure = &ruleDataSource{}
)

type ruleDataSource struct {
	client *client.AggregatedClient
}

// NewRuleDataSource returns the single work item type rule data source.
func NewRuleDataSource() datasource.DataSource {
	return &ruleDataSource{}
}

type ruleDataSourceModel struct {
	ID                types.String `tfsdk:"id"`
	ProcessID         types.String `tfsdk:"process_id"`
	WorkItemTypeID    types.String `tfsdk:"work_item_type_id"`
	Name              types.String `tfsdk:"name"`
	IsEnabled         types.Bool   `tfsdk:"is_enabled"`
	CustomizationType types.String `tfsdk:"customization_type"`
	URL               types.String `tfsdk:"url"`
	Conditions        types.List   `tfsdk:"conditions"`
	Actions           types.List   `tfsdk:"actions"`
}

func (d *ruleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_rule"
}

func (d *ruleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one rule of a work item type in a process, including a system rule that cannot be managed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the rule.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the work item type, for example `Microsoft.VSTS.WorkItemTypes.Bug`.",
				Validators:  []validator.String{processNonWhiteSpaceValidator},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "Name of the rule. System rules have none.",
			},
			"is_enabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the rule is enabled.",
			},
			"customization_type": schema.StringAttribute{
				Computed:    true,
				Description: "Whether the rule is `system` generated or created by a user (`custom`/`inherited`).",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "URL of the rule.",
			},
			"conditions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The conditions that trigger the rule.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"condition_type": schema.StringAttribute{
							Computed:    true,
							Description: "Type of the condition, for example `when` or `whenNotChanged`.",
						},
						"field": schema.StringAttribute{
							Computed:    true,
							Description: "Reference name of the field the condition tests.",
						},
						"value": schema.StringAttribute{
							Computed:    true,
							Description: "Value the condition compares against.",
						},
					},
				},
			},
			"actions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The actions the rule takes.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"action_type": schema.StringAttribute{
							Computed:    true,
							Description: "Type of the action, for example `makeReadOnly`.",
						},
						"target_field": schema.StringAttribute{
							Computed:    true,
							Description: "Reference name of the field the action applies to.",
						},
						"value": schema.StringAttribute{
							Computed:    true,
							Description: "Value the action applies.",
						},
					},
				},
			},
		},
	}
}

func (d *ruleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *ruleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_rule data source Read: provider client not configured")
		return
	}

	var model ruleDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	processID, err := parseDataSourceUUID("process_id", model.ProcessID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid process id", err.Error())
		return
	}
	ruleID, err := parseDataSourceUUID("id", model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid rule id", err.Error())
		return
	}
	witRefName := model.WorkItemTypeID.ValueString()

	rule, err := d.client.WorkItemTrackingProcessClient.GetProcessWorkItemTypeRule(ctx, workitemtrackingprocess.GetProcessWorkItemTypeRuleArgs{
		ProcessId:  &processID,
		WitRefName: &witRefName,
		RuleId:     &ruleID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("rule %s not found on work item type %s in process %s", ruleID, witRefName, processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading rule %s of work item type %s in process %s: %s", ruleID, witRefName, processID, err))
		return
	}
	if rule == nil {
		resp.Diagnostics.AddError("Not found", fmt.Sprintf("rule %s not found on work item type %s in process %s", ruleID, witRefName, processID))
		return
	}

	conditions, diags := flattenRuleConditionsForDataSource(rule.Conditions)
	resp.Diagnostics.Append(diags...)
	actions, diags := flattenRuleActionsForDataSource(rule.Actions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	customization := types.StringNull()
	if rule.CustomizationType != nil {
		customization = types.StringValue(string(*rule.CustomizationType))
	}

	model.ID = types.StringValue(ruleID.String())
	model.ProcessID = types.StringValue(processID.String())
	model.Name = optionalString(rule.Name)
	// The API reports isDisabled; an absent property means enabled.
	model.IsEnabled = types.BoolValue(rule.IsDisabled == nil || !*rule.IsDisabled)
	model.CustomizationType = customization
	model.URL = optionalString(rule.Url)
	model.Conditions = conditions
	model.Actions = actions
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
