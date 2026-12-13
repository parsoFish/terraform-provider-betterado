package workitemtrackingprocess

// data_rules_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_rules data source (all rules of a work
// item type, system rules included).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &rulesDataSource{}
	_ datasource.DataSourceWithConfigure = &rulesDataSource{}
)

type rulesDataSource struct {
	client *client.AggregatedClient
}

// NewRulesDataSource returns the work item type rules data source.
func NewRulesDataSource() datasource.DataSource {
	return &rulesDataSource{}
}

type rulesDataSourceModel struct {
	ID             types.String `tfsdk:"id"`
	ProcessID      types.String `tfsdk:"process_id"`
	WorkItemTypeID types.String `tfsdk:"work_item_type_id"`
	Rules          types.List   `tfsdk:"rules"`
}

var (
	ruleDSConditionAttrTypes = map[string]attr.Type{
		"condition_type": types.StringType,
		"field":          types.StringType,
		"value":          types.StringType,
	}
	ruleDSActionAttrTypes = map[string]attr.Type{
		"action_type":  types.StringType,
		"target_field": types.StringType,
		"value":        types.StringType,
	}
	ruleDSAttrTypes = map[string]attr.Type{
		"id":                 types.StringType,
		"name":               types.StringType,
		"is_enabled":         types.BoolType,
		"customization_type": types.StringType,
		"url":                types.StringType,
		"conditions":         types.ListType{ElemType: types.ObjectType{AttrTypes: ruleDSConditionAttrTypes}},
		"actions":            types.ListType{ElemType: types.ObjectType{AttrTypes: ruleDSActionAttrTypes}},
	}
)

func (d *rulesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_rules"
}

func (d *rulesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the rules of a work item type in a process, including the system rules that cannot be managed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, `<process_id>/<work_item_type_id>`.",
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
			"rules": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The rules of the work item type.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the rule.",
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
				},
			},
		},
	}
}

func (d *rulesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *rulesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_rules data source Read: provider client not configured")
		return
	}

	var model rulesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	processID, err := parseDataSourceUUID("process_id", model.ProcessID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid process id", err.Error())
		return
	}
	witRefName := model.WorkItemTypeID.ValueString()

	rules, err := d.client.WorkItemTrackingProcessClient.GetProcessWorkItemTypeRules(ctx, workitemtrackingprocess.GetProcessWorkItemTypeRulesArgs{
		ProcessId:  &processID,
		WitRefName: &witRefName,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("work item type %s not found in process %s", witRefName, processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading rules of work item type %s in process %s: %s", witRefName, processID, err))
		return
	}

	list, diags := flattenRulesForDataSource(rules)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(processID.String() + "/" + witRefName)
	model.Rules = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenRulesForDataSource(rules *[]workitemtrackingprocess.ProcessRule) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	ruleType := types.ObjectType{AttrTypes: ruleDSAttrTypes}
	objs := []attr.Value{}
	if rules == nil {
		list, d := types.ListValue(ruleType, objs)
		return list, d
	}

	for _, rule := range *rules {
		id := types.StringNull()
		if rule.Id != nil {
			id = types.StringValue(rule.Id.String())
		}
		customization := types.StringNull()
		if rule.CustomizationType != nil {
			customization = types.StringValue(string(*rule.CustomizationType))
		}
		// The API reports isDisabled; an absent property means enabled.
		enabled := types.BoolValue(rule.IsDisabled == nil || !*rule.IsDisabled)

		conditions, d := flattenRuleConditionsForDataSource(rule.Conditions)
		diags.Append(d...)
		actions, d := flattenRuleActionsForDataSource(rule.Actions)
		diags.Append(d...)

		obj, d := types.ObjectValue(ruleDSAttrTypes, map[string]attr.Value{
			"id":                 id,
			"name":               optionalString(rule.Name),
			"is_enabled":         enabled,
			"customization_type": customization,
			"url":                optionalString(rule.Url),
			"conditions":         conditions,
			"actions":            actions,
		})
		diags.Append(d...)
		objs = append(objs, obj)
	}
	list, d := types.ListValue(ruleType, objs)
	diags.Append(d...)
	return list, diags
}

func flattenRuleConditionsForDataSource(conditions *[]workitemtrackingprocess.RuleCondition) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	objs := []attr.Value{}
	if conditions != nil {
		for _, c := range *conditions {
			conditionType := types.StringNull()
			if c.ConditionType != nil {
				conditionType = types.StringValue(string(*c.ConditionType))
			}
			obj, d := types.ObjectValue(ruleDSConditionAttrTypes, map[string]attr.Value{
				"condition_type": conditionType,
				"field":          optionalString(c.Field),
				"value":          optionalString(c.Value),
			})
			diags.Append(d...)
			objs = append(objs, obj)
		}
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: ruleDSConditionAttrTypes}, objs)
	diags.Append(d...)
	return list, diags
}

func flattenRuleActionsForDataSource(actions *[]workitemtrackingprocess.RuleAction) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	objs := []attr.Value{}
	if actions != nil {
		for _, a := range *actions {
			actionType := types.StringNull()
			if a.ActionType != nil {
				actionType = types.StringValue(string(*a.ActionType))
			}
			obj, d := types.ObjectValue(ruleDSActionAttrTypes, map[string]attr.Value{
				"action_type":  actionType,
				"target_field": optionalString(a.TargetField),
				"value":        optionalString(a.Value),
			})
			diags.Append(d...)
			objs = append(objs, obj)
		}
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: ruleDSActionAttrTypes}, objs)
	diags.Append(d...)
	return list, diags
}
