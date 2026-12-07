package work

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

type teamBacklogConfigurationModel struct {
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`

	ID                       types.String `tfsdk:"id"`
	BacklogFields            types.Object `tfsdk:"backlog_fields"`
	BugsBehavior             types.String `tfsdk:"bugs_behavior"`
	HiddenBacklogs           types.List   `tfsdk:"hidden_backlogs"`
	IsBugsBehaviorConfigured types.Bool   `tfsdk:"is_bugs_behavior_configured"`
	PortfolioBacklogs        types.List   `tfsdk:"portfolio_backlogs"`
	RequirementBacklog       types.Object `tfsdk:"requirement_backlog"`
	TaskBacklog              types.Object `tfsdk:"task_backlog"`
	WorkItemTypeMappedStates types.List   `tfsdk:"work_item_type_mapped_states"`
}

type teamBacklogConfigurationFieldsModel struct {
	TypeFields types.Map `tfsdk:"type_fields"`
}

type teamBacklogConfigurationMappedStatesModel struct {
	WorkItemTypeName types.String `tfsdk:"work_item_type_name"`
	States           types.Map    `tfsdk:"states"`
}

type teamBacklogConfigurationLevelModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Rank                types.Int64  `tfsdk:"rank"`
	Type                types.String `tfsdk:"type"`
	Color               types.String `tfsdk:"color"`
	IsHidden            types.Bool   `tfsdk:"is_hidden"`
	WorkItemCountLimit  types.Int64  `tfsdk:"work_item_count_limit"`
	DefaultWorkItemType types.Object `tfsdk:"default_work_item_type"`
	WorkItemTypes       types.List   `tfsdk:"work_item_types"`
	AddPanelFields      types.List   `tfsdk:"add_panel_fields"`
	ColumnFields        types.List   `tfsdk:"column_fields"`
}

type teamBacklogConfigurationWorkItemTypeModel struct {
	Name types.String `tfsdk:"name"`
}

type teamBacklogConfigurationFieldModel struct {
	ReferenceName types.String `tfsdk:"reference_name"`
	Name          types.String `tfsdk:"name"`
}

type teamBacklogConfigurationColumnModel struct {
	FieldReferenceName types.String `tfsdk:"field_reference_name"`
	FieldName          types.String `tfsdk:"field_name"`
	Width              types.Int64  `tfsdk:"width"`
}

var (
	teamBacklogConfigurationWorkItemTypeAttrTypes = map[string]attr.Type{"name": types.StringType}
	teamBacklogConfigurationFieldAttrTypes        = map[string]attr.Type{"reference_name": types.StringType, "name": types.StringType}
	teamBacklogConfigurationColumnAttrTypes       = map[string]attr.Type{
		"field_reference_name": types.StringType,
		"field_name":           types.StringType,
		"width":                types.Int64Type,
	}
	teamBacklogConfigurationFieldsAttrTypes = map[string]attr.Type{"type_fields": types.MapType{ElemType: types.StringType}}
	teamBacklogConfigurationMappedAttrTypes = map[string]attr.Type{
		"work_item_type_name": types.StringType,
		"states":              types.MapType{ElemType: types.StringType},
	}
	teamBacklogConfigurationLevelAttrTypes = map[string]attr.Type{
		"id":                     types.StringType,
		"name":                   types.StringType,
		"rank":                   types.Int64Type,
		"type":                   types.StringType,
		"color":                  types.StringType,
		"is_hidden":              types.BoolType,
		"work_item_count_limit":  types.Int64Type,
		"default_work_item_type": types.ObjectType{AttrTypes: teamBacklogConfigurationWorkItemTypeAttrTypes},
		"work_item_types":        types.ListType{ElemType: types.ObjectType{AttrTypes: teamBacklogConfigurationWorkItemTypeAttrTypes}},
		"add_panel_fields":       types.ListType{ElemType: types.ObjectType{AttrTypes: teamBacklogConfigurationFieldAttrTypes}},
		"column_fields":          types.ListType{ElemType: types.ObjectType{AttrTypes: teamBacklogConfigurationColumnAttrTypes}},
	}
)

// flattenTeamBacklogConfiguration builds the data source state from the lookup
// keys and the configuration the service returned. Absent scalars and objects
// are null; absent lists and maps are empty, never null.
func flattenTeamBacklogConfiguration(ctx context.Context, cfg teamBacklogConfigurationModel, in *adowork.BacklogConfiguration) (teamBacklogConfigurationModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := teamBacklogConfigurationModel{
		ProjectID:                cfg.ProjectID,
		TeamID:                   cfg.TeamID,
		ID:                       types.StringValue(cfg.ProjectID.ValueString() + "/" + cfg.TeamID.ValueString()),
		BugsBehavior:             types.StringNull(),
		IsBugsBehaviorConfigured: types.BoolPointerValue(in.IsBugsBehaviorConfigured),
		BacklogFields:            types.ObjectNull(teamBacklogConfigurationFieldsAttrTypes),
	}
	if in.BugsBehavior != nil {
		out.BugsBehavior = types.StringValue(string(*in.BugsBehavior))
	}

	var d diag.Diagnostics
	hidden := []string{}
	if in.HiddenBacklogs != nil {
		hidden = *in.HiddenBacklogs
	}
	out.HiddenBacklogs, d = types.ListValueFrom(ctx, types.StringType, hidden)
	diags.Append(d...)

	if in.BacklogFields != nil {
		typeFields := map[string]string{}
		if in.BacklogFields.TypeFields != nil {
			typeFields = *in.BacklogFields.TypeFields
		}
		m, d := types.MapValueFrom(ctx, types.StringType, typeFields)
		diags.Append(d...)
		out.BacklogFields, d = types.ObjectValueFrom(ctx, teamBacklogConfigurationFieldsAttrTypes, teamBacklogConfigurationFieldsModel{TypeFields: m})
		diags.Append(d...)
	}

	portfolio := []teamBacklogConfigurationLevelModel{}
	if in.PortfolioBacklogs != nil {
		for i := range *in.PortfolioBacklogs {
			level, d := flattenTeamBacklogConfigurationLevel(ctx, &(*in.PortfolioBacklogs)[i])
			diags.Append(d...)
			portfolio = append(portfolio, level)
		}
	}
	out.PortfolioBacklogs, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogConfigurationLevelAttrTypes}, portfolio)
	diags.Append(d...)

	out.RequirementBacklog, d = flattenTeamBacklogConfigurationLevelObject(ctx, in.RequirementBacklog)
	diags.Append(d...)
	out.TaskBacklog, d = flattenTeamBacklogConfigurationLevelObject(ctx, in.TaskBacklog)
	diags.Append(d...)

	mapped := []teamBacklogConfigurationMappedStatesModel{}
	if in.WorkItemTypeMappedStates != nil {
		for _, info := range *in.WorkItemTypeMappedStates {
			states := map[string]string{}
			if info.States != nil {
				states = *info.States
			}
			m, d := types.MapValueFrom(ctx, types.StringType, states)
			diags.Append(d...)
			mapped = append(mapped, teamBacklogConfigurationMappedStatesModel{
				WorkItemTypeName: types.StringPointerValue(info.WorkItemTypeName),
				States:           m,
			})
		}
	}
	out.WorkItemTypeMappedStates, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogConfigurationMappedAttrTypes}, mapped)
	diags.Append(d...)

	return out, diags
}

func flattenTeamBacklogConfigurationLevelObject(ctx context.Context, level *adowork.BacklogLevelConfiguration) (types.Object, diag.Diagnostics) {
	if level == nil {
		return types.ObjectNull(teamBacklogConfigurationLevelAttrTypes), nil
	}
	model, diags := flattenTeamBacklogConfigurationLevel(ctx, level)
	obj, d := types.ObjectValueFrom(ctx, teamBacklogConfigurationLevelAttrTypes, model)
	diags.Append(d...)
	return obj, diags
}

func flattenTeamBacklogConfigurationLevel(ctx context.Context, level *adowork.BacklogLevelConfiguration) (teamBacklogConfigurationLevelModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := teamBacklogConfigurationLevelModel{
		ID:                 types.StringPointerValue(level.Id),
		Name:               types.StringPointerValue(level.Name),
		Color:              types.StringPointerValue(level.Color),
		IsHidden:           types.BoolPointerValue(level.IsHidden),
		Rank:               teamBacklogConfigurationInt64(level.Rank),
		WorkItemCountLimit: teamBacklogConfigurationInt64(level.WorkItemCountLimit),
		Type:               types.StringNull(),
		DefaultWorkItemType: types.ObjectNull(
			teamBacklogConfigurationWorkItemTypeAttrTypes,
		),
	}
	if level.Type != nil {
		out.Type = types.StringValue(string(*level.Type))
	}

	var d diag.Diagnostics
	if level.DefaultWorkItemType != nil {
		out.DefaultWorkItemType, d = types.ObjectValueFrom(ctx, teamBacklogConfigurationWorkItemTypeAttrTypes,
			teamBacklogConfigurationWorkItemTypeModel{Name: types.StringPointerValue(level.DefaultWorkItemType.Name)})
		diags.Append(d...)
	}

	wits := []teamBacklogConfigurationWorkItemTypeModel{}
	if level.WorkItemTypes != nil {
		for _, w := range *level.WorkItemTypes {
			wits = append(wits, teamBacklogConfigurationWorkItemTypeModel{Name: types.StringPointerValue(w.Name)})
		}
	}
	out.WorkItemTypes, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogConfigurationWorkItemTypeAttrTypes}, wits)
	diags.Append(d...)

	panel := []teamBacklogConfigurationFieldModel{}
	if level.AddPanelFields != nil {
		for _, f := range *level.AddPanelFields {
			panel = append(panel, teamBacklogConfigurationFieldModel{
				ReferenceName: types.StringPointerValue(f.ReferenceName),
				Name:          types.StringPointerValue(f.Name),
			})
		}
	}
	out.AddPanelFields, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogConfigurationFieldAttrTypes}, panel)
	diags.Append(d...)

	cols := []teamBacklogConfigurationColumnModel{}
	if level.ColumnFields != nil {
		for _, c := range *level.ColumnFields {
			col := teamBacklogConfigurationColumnModel{
				FieldReferenceName: types.StringNull(),
				FieldName:          types.StringNull(),
				Width:              teamBacklogConfigurationInt64(c.Width),
			}
			if c.ColumnFieldReference != nil {
				col.FieldReferenceName = types.StringPointerValue(c.ColumnFieldReference.ReferenceName)
				col.FieldName = types.StringPointerValue(c.ColumnFieldReference.Name)
			}
			cols = append(cols, col)
		}
	}
	out.ColumnFields, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogConfigurationColumnAttrTypes}, cols)
	diags.Append(d...)

	return out, diags
}

func teamBacklogConfigurationInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}
