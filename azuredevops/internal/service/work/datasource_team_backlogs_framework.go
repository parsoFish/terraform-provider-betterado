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
	_ datasource.DataSource              = (*TeamBacklogsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamBacklogsDataSource)(nil)
)

var teamBacklogsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// TeamBacklogsDataSource implements the betterado_team_backlogs data source: every
// backlog level (Epics, Features, Stories, Tasks, ...) of a team, as the team's
// process defines them. Read-only; the API has no write route for a backlog level.
type TeamBacklogsDataSource struct {
	client *client.AggregatedClient
}

// NewTeamBacklogsDataSource returns a new datasource.DataSource.
func NewTeamBacklogsDataSource() datasource.DataSource {
	return &TeamBacklogsDataSource{}
}

type teamBacklogsModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Backlogs  types.List   `tfsdk:"backlogs"`
}

type teamBacklogsLevelModel struct {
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

type teamBacklogsWorkItemTypeModel struct {
	Name types.String `tfsdk:"name"`
}

type teamBacklogsFieldModel struct {
	ReferenceName types.String `tfsdk:"reference_name"`
	Name          types.String `tfsdk:"name"`
}

type teamBacklogsColumnModel struct {
	FieldReferenceName types.String `tfsdk:"field_reference_name"`
	FieldName          types.String `tfsdk:"field_name"`
	Width              types.Int64  `tfsdk:"width"`
}

var (
	teamBacklogsWorkItemTypeAttrTypes = map[string]attr.Type{"name": types.StringType}
	teamBacklogsFieldAttrTypes        = map[string]attr.Type{"reference_name": types.StringType, "name": types.StringType}
	teamBacklogsColumnAttrTypes       = map[string]attr.Type{
		"field_reference_name": types.StringType,
		"field_name":           types.StringType,
		"width":                types.Int64Type,
	}
	teamBacklogsLevelAttrTypes = map[string]attr.Type{
		"id":                     types.StringType,
		"name":                   types.StringType,
		"rank":                   types.Int64Type,
		"type":                   types.StringType,
		"color":                  types.StringType,
		"is_hidden":              types.BoolType,
		"work_item_count_limit":  types.Int64Type,
		"default_work_item_type": types.ObjectType{AttrTypes: teamBacklogsWorkItemTypeAttrTypes},
		"work_item_types":        types.ListType{ElemType: types.ObjectType{AttrTypes: teamBacklogsWorkItemTypeAttrTypes}},
		"add_panel_fields":       types.ListType{ElemType: types.ObjectType{AttrTypes: teamBacklogsFieldAttrTypes}},
		"column_fields":          types.ListType{ElemType: types.ObjectType{AttrTypes: teamBacklogsColumnAttrTypes}},
	}
)

func (d *TeamBacklogsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_backlogs"
}

func (d *TeamBacklogsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{stringvalidator.RegexMatches(teamBacklogsUUIDPattern, "must be a valid UUID")}
	witRef := map[string]schema.Attribute{
		"name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list every backlog level of an Azure DevOps team (for example Epics, Features, Stories and Tasks), as defined by the team's process, highest level first.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID, `project_id/team_id`.",
			},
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
			"backlogs": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The backlog levels of the team, in the order the service returns them (highest rank first).",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                    schema.StringAttribute{Computed: true, Description: "The ID of the backlog level, the category reference name of the process, for example `Microsoft.RequirementCategory`."},
						"name":                  schema.StringAttribute{Computed: true, Description: "The name of the backlog level, for example `Stories`."},
						"rank":                  schema.Int64Attribute{Computed: true, Description: "The rank of the backlog level (the task backlog is 1; higher is further up the hierarchy)."},
						"type":                  schema.StringAttribute{Computed: true, Description: "The type of the backlog level: `portfolio`, `requirement` or `task`."},
						"color":                 schema.StringAttribute{Computed: true, Description: "The colour of the backlog level, as a hex string."},
						"is_hidden":             schema.BoolAttribute{Computed: true, Description: "Whether the backlog level is hidden for the team."},
						"work_item_count_limit": schema.Int64Attribute{Computed: true, Description: "The maximum number of work items the backlog shows."},
						"default_work_item_type": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The work item type a new item of this backlog level defaults to.",
							Attributes:  witRef,
						},
						"work_item_types": schema.ListNestedAttribute{
							Computed:     true,
							Description:  "The work item types that take part in this backlog level.",
							NestedObject: schema.NestedAttributeObject{Attributes: witRef},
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
				},
			},
		},
	}
}

func (d *TeamBacklogsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TeamBacklogsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg teamBacklogsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	levels, err := d.client.WorkClient.GetBacklogs(d.client.Ctx, adowork.GetBacklogsArgs{
		Project: converter.String(cfg.ProjectID.ValueString()),
		Team:    converter.String(cfg.TeamID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"reading team backlogs",
			fmt.Sprintf("List the backlog levels of team %q in project %q: %v", cfg.TeamID.ValueString(), cfg.ProjectID.ValueString(), err),
		)
		return
	}

	state, diags := teamBacklogsFlatten(ctx, cfg, levels)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// teamBacklogsFlatten builds the data source state from the configured lookup
// keys and the backlog levels the service returned. An absent answer is an empty
// list, never null.
func teamBacklogsFlatten(ctx context.Context, cfg teamBacklogsModel, levels *[]adowork.BacklogLevelConfiguration) (teamBacklogsModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	models := []teamBacklogsLevelModel{}
	if levels != nil {
		for _, level := range *levels {
			m, d := teamBacklogsFlattenLevel(ctx, level)
			diags.Append(d...)
			models = append(models, m)
		}
	}
	list, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogsLevelAttrTypes}, models)
	diags.Append(d...)
	return teamBacklogsModel{
		ID:        types.StringValue(cfg.ProjectID.ValueString() + "/" + cfg.TeamID.ValueString()),
		ProjectID: cfg.ProjectID,
		TeamID:    cfg.TeamID,
		Backlogs:  list,
	}, diags
}

func teamBacklogsFlattenLevel(ctx context.Context, level adowork.BacklogLevelConfiguration) (teamBacklogsLevelModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := teamBacklogsLevelModel{
		ID:                 types.StringPointerValue(level.Id),
		Name:               types.StringPointerValue(level.Name),
		Color:              types.StringPointerValue(level.Color),
		IsHidden:           types.BoolPointerValue(level.IsHidden),
		Rank:               teamBacklogsInt64(level.Rank),
		WorkItemCountLimit: teamBacklogsInt64(level.WorkItemCountLimit),
		Type:               types.StringNull(),
	}
	if level.Type != nil {
		out.Type = types.StringValue(string(*level.Type))
	}

	out.DefaultWorkItemType = types.ObjectNull(teamBacklogsWorkItemTypeAttrTypes)
	if level.DefaultWorkItemType != nil {
		obj, d := types.ObjectValueFrom(ctx, teamBacklogsWorkItemTypeAttrTypes,
			teamBacklogsWorkItemTypeModel{Name: types.StringPointerValue(level.DefaultWorkItemType.Name)})
		diags.Append(d...)
		out.DefaultWorkItemType = obj
	}

	wits := []teamBacklogsWorkItemTypeModel{}
	if level.WorkItemTypes != nil {
		for _, w := range *level.WorkItemTypes {
			wits = append(wits, teamBacklogsWorkItemTypeModel{Name: types.StringPointerValue(w.Name)})
		}
	}
	var d diag.Diagnostics
	out.WorkItemTypes, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogsWorkItemTypeAttrTypes}, wits)
	diags.Append(d...)

	panel := []teamBacklogsFieldModel{}
	if level.AddPanelFields != nil {
		for _, f := range *level.AddPanelFields {
			panel = append(panel, teamBacklogsFieldFromReference(f))
		}
	}
	out.AddPanelFields, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogsFieldAttrTypes}, panel)
	diags.Append(d...)

	cols := []teamBacklogsColumnModel{}
	if level.ColumnFields != nil {
		for _, c := range *level.ColumnFields {
			col := teamBacklogsColumnModel{
				FieldReferenceName: types.StringNull(),
				FieldName:          types.StringNull(),
				Width:              teamBacklogsInt64(c.Width),
			}
			if c.ColumnFieldReference != nil {
				col.FieldReferenceName = types.StringPointerValue(c.ColumnFieldReference.ReferenceName)
				col.FieldName = types.StringPointerValue(c.ColumnFieldReference.Name)
			}
			cols = append(cols, col)
		}
	}
	out.ColumnFields, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: teamBacklogsColumnAttrTypes}, cols)
	diags.Append(d...)

	return out, diags
}

func teamBacklogsFieldFromReference(f workitemtracking.WorkItemFieldReference) teamBacklogsFieldModel {
	return teamBacklogsFieldModel{
		ReferenceName: types.StringPointerValue(f.ReferenceName),
		Name:          types.StringPointerValue(f.Name),
	}
}

func teamBacklogsInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}
