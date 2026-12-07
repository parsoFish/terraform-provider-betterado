package work

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamBacklogDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamBacklogDataSource)(nil)
)

var teamBacklogUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// TeamBacklogDataSource implements the betterado_team_backlog data source: one
// backlog level (Features, Stories, Tasks, ...) of a team, as the process
// defines it. Read-only; the API has no write route for a backlog level.
type TeamBacklogDataSource struct {
	client *client.AggregatedClient
}

// NewTeamBacklogDataSource returns a new datasource.DataSource.
func NewTeamBacklogDataSource() datasource.DataSource {
	return &TeamBacklogDataSource{}
}

type teamBacklogModel struct {
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	BacklogID types.String `tfsdk:"backlog_id"`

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

type teamBacklogWorkItemTypeModel struct {
	Name types.String `tfsdk:"name"`
}

type teamBacklogFieldModel struct {
	ReferenceName types.String `tfsdk:"reference_name"`
	Name          types.String `tfsdk:"name"`
}

type teamBacklogColumnModel struct {
	FieldReferenceName types.String `tfsdk:"field_reference_name"`
	FieldName          types.String `tfsdk:"field_name"`
	Width              types.Int64  `tfsdk:"width"`
}

var (
	teamBacklogWorkItemTypeAttrTypes = map[string]attr.Type{"name": types.StringType}
	teamBacklogFieldAttrTypes        = map[string]attr.Type{"reference_name": types.StringType, "name": types.StringType}
	teamBacklogColumnAttrTypes       = map[string]attr.Type{
		"field_reference_name": types.StringType,
		"field_name":           types.StringType,
		"width":                types.Int64Type,
	}
)

func (d *TeamBacklogDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_backlog"
}

func (d *TeamBacklogDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{stringvalidator.RegexMatches(teamBacklogUUIDPattern, "must be a valid UUID")}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read one backlog level of an Azure DevOps team (for example Epics, Features, Stories or Tasks), as defined by the team's process.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  uuidValidator,
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (GUID) of the team.",
				Validators:  uuidValidator,
			},
			"backlog_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the backlog level, the category reference name of the process, for example `Microsoft.RequirementCategory`, `Microsoft.FeatureCategory`, `Microsoft.EpicCategory` or `Microsoft.TaskCategory`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the backlog level, as the service returns it.",
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the backlog level, for example `Stories`.",
			},
			"rank": schema.Int64Attribute{
				Computed:    true,
				Description: "The rank of the backlog level (the task backlog is 1; higher is further up the hierarchy).",
			},
			"type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the backlog level: `portfolio`, `requirement` or `task`.",
			},
			"color": schema.StringAttribute{
				Computed:    true,
				Description: "The colour of the backlog level, as an ARGB hex string.",
			},
			"is_hidden": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the backlog level is hidden for the team.",
			},
			"work_item_count_limit": schema.Int64Attribute{
				Computed:    true,
				Description: "The maximum number of work items the backlog shows.",
			},
			"default_work_item_type": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The work item type a new item of this backlog level defaults to.",
				Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
				},
			},
			"work_item_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The work item types that take part in this backlog level.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
					},
				},
			},
			"add_panel_fields": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The fields shown in the backlog's add panel.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the field, for example `System.Title`."},
						"name":           schema.StringAttribute{Computed: true, Description: "The friendly name of the field."},
					},
				},
			},
			"column_fields": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The default columns of the backlog, in order.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"field_reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the column's field."},
						"field_name":           schema.StringAttribute{Computed: true, Description: "The friendly name of the column's field."},
						"width":                schema.Int64Attribute{Computed: true, Description: "The width of the column."},
					},
				},
			},
		},
	}
}

func (d *TeamBacklogDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *TeamBacklogDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg teamBacklogModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	level, err := d.client.WorkClient.GetBacklog(d.client.Ctx, adowork.GetBacklogArgs{
		Project: converter.String(cfg.ProjectID.ValueString()),
		Team:    converter.String(cfg.TeamID.ValueString()),
		Id:      converter.String(cfg.BacklogID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"reading team backlog level",
			fmt.Sprintf("Get backlog level %q of team %q: %v", cfg.BacklogID.ValueString(), cfg.TeamID.ValueString(), err),
		)
		return
	}
	if level == nil || level.Id == nil {
		resp.Diagnostics.AddError(
			"reading team backlog level",
			fmt.Sprintf("backlog level %q of team %q: the service returned no id", cfg.BacklogID.ValueString(), cfg.TeamID.ValueString()),
		)
		return
	}

	state, diags := flattenTeamBacklog(ctx, cfg, level)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenTeamBacklog builds the data source state from the configured lookup
// keys and the backlog level the service returned.
func flattenTeamBacklog(ctx context.Context, cfg teamBacklogModel, level *adowork.BacklogLevelConfiguration) (teamBacklogModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := teamBacklogModel{
		ProjectID:          cfg.ProjectID,
		TeamID:             cfg.TeamID,
		BacklogID:          cfg.BacklogID,
		ID:                 types.StringPointerValue(level.Id),
		Name:               types.StringPointerValue(level.Name),
		Color:              types.StringPointerValue(level.Color),
		IsHidden:           types.BoolPointerValue(level.IsHidden),
		Rank:               teamBacklogInt64(level.Rank),
		WorkItemCountLimit: teamBacklogInt64(level.WorkItemCountLimit),
		Type:               types.StringNull(),
	}
	if level.Type != nil {
		out.Type = types.StringValue(string(*level.Type))
	}

	out.DefaultWorkItemType = types.ObjectNull(teamBacklogWorkItemTypeAttrTypes)
	if level.DefaultWorkItemType != nil {
		obj, d := types.ObjectValueFrom(ctx, teamBacklogWorkItemTypeAttrTypes,
			teamBacklogWorkItemTypeModel{Name: types.StringPointerValue(level.DefaultWorkItemType.Name)})
		diags.Append(d...)
		out.DefaultWorkItemType = obj
	}

	var wits []teamBacklogWorkItemTypeModel
	if level.WorkItemTypes != nil {
		for _, w := range *level.WorkItemTypes {
			wits = append(wits, teamBacklogWorkItemTypeModel{Name: types.StringPointerValue(w.Name)})
		}
	}
	var d diag.Diagnostics
	out.WorkItemTypes, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogWorkItemTypeAttrTypes}, teamBacklogNonNil(wits))
	diags.Append(d...)

	var panel []teamBacklogFieldModel
	if level.AddPanelFields != nil {
		for _, f := range *level.AddPanelFields {
			panel = append(panel, teamBacklogFieldFromReference(f))
		}
	}
	out.AddPanelFields, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogFieldAttrTypes}, teamBacklogNonNil(panel))
	diags.Append(d...)

	var cols []teamBacklogColumnModel
	if level.ColumnFields != nil {
		for _, c := range *level.ColumnFields {
			col := teamBacklogColumnModel{
				FieldReferenceName: types.StringNull(),
				FieldName:          types.StringNull(),
				Width:              teamBacklogInt64(c.Width),
			}
			if c.ColumnFieldReference != nil {
				col.FieldReferenceName = types.StringPointerValue(c.ColumnFieldReference.ReferenceName)
				col.FieldName = types.StringPointerValue(c.ColumnFieldReference.Name)
			}
			cols = append(cols, col)
		}
	}
	out.ColumnFields, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogColumnAttrTypes}, teamBacklogNonNil(cols))
	diags.Append(d...)

	return out, diags
}

func teamBacklogFieldFromReference(f workitemtracking.WorkItemFieldReference) teamBacklogFieldModel {
	return teamBacklogFieldModel{
		ReferenceName: types.StringPointerValue(f.ReferenceName),
		Name:          types.StringPointerValue(f.Name),
	}
}

func teamBacklogInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// teamBacklogNonNil returns a non-nil slice so an absent list becomes an empty list,
// never null, in the state.
func teamBacklogNonNil[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}
