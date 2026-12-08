package work

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var taskboardColumnsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// taskboardColumnsMinColumns is the fewest columns the service accepts: it
// answers "Taskboard columns count 0 is less than the minimum columns 2 allowed".
const taskboardColumnsMinColumns = 2

const (
	taskboardColumnsResourceDescription = "Manages the taskboard columns of one Azure DevOps team: the columns of the team's sprint taskboard and which " +
		"state of which work item type each column maps to. Every team has taskboard columns from the day it is created, so creating the resource " +
		"adopts them: it records the columns the team has and replaces the set with the one in the configuration " +
		"(the service needs at least two columns). Destroying the resource puts the recorded columns back " +
		"(a resource that was imported has no record and leaves the columns as they are). " +
		"The service keeps reporting the columns as customized once they have been written."
	taskboardColumnsDataSourceDescription = "Use this data source to read the taskboard columns of an Azure DevOps team and the state of each work item type that maps to each column."
	taskboardColumnsColumnsDescription    = "The taskboard columns, in board order. The service rejects a set whose mappings name an unknown work item type or state."
)

func taskboardColumnsUUIDValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(taskboardColumnsUUIDPattern, "must be a valid UUID")}
}

func taskboardColumnsResourceSchema() schema.Schema {
	return schema.Schema{
		Description: taskboardColumnsResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project_id>/<team_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project. Changing it forces a new resource.",
				Validators:    taskboardColumnsUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team. Changing it forces a new resource.",
				Validators:    taskboardColumnsUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"columns": schema.ListNestedAttribute{
				Required:    true,
				Description: taskboardColumnsColumnsDescription,
				Validators:  []validator.List{listvalidator.SizeAtLeast(taskboardColumnsMinColumns), taskboardColumnsOrderMatchesPosition{}},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the column. A column keeps its id when an update leaves its name unchanged.",
						},
						"name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the column.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"order": schema.Int64Attribute{
							Optional:    true,
							Computed:    true,
							Description: "The zero-based position of the column on the board. The service numbers the columns from 0 in the sequence listed, so a value other than the column's position in `columns` is rejected; set it to pin the position, change it by reordering the list. Omit to let the service number the columns.",
							Validators:  []validator.Int64{int64validator.AtLeast(0)},
						},
						"mappings": schema.SetNestedAttribute{
							Optional:    true,
							Computed:    true,
							Description: "The work item type states that belong to the column: moving a card into the column sets its state. Omit for a column with no mapped states.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"work_item_type": schema.StringAttribute{
										Required:    true,
										Description: "The name of the work item type, for example `Task`.",
										Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
									},
									"state": schema.StringAttribute{
										Required:    true,
										Description: "The state of the work item type that the column stands for, for example `Active`.",
										Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
									},
								},
							},
						},
					},
				},
			},
			"is_customized": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the team's taskboard columns are customized (true) or the process defaults (false).",
			},
			"is_valid": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether every work item type and state the columns reference is valid.",
			},
			"validation_message": schema.StringAttribute{
				Computed:    true,
				Description: "The reason the columns are invalid, when `is_valid` is false.",
			},
		},
	}
}

func taskboardColumnsDataSourceSchema() datasourceschema.Schema {
	return datasourceschema.Schema{
		Description: taskboardColumnsDataSourceDescription,
		Attributes: map[string]datasourceschema.Attribute{
			"id": datasourceschema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<team_id>`.",
			},
			"project_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  taskboardColumnsUUIDValidators(),
			},
			"team_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team.",
				Validators:  taskboardColumnsUUIDValidators(),
			},
			"columns": datasourceschema.ListNestedAttribute{
				Computed:    true,
				Description: "The taskboard columns, in board order. Empty when the team uses the process defaults.",
				NestedObject: datasourceschema.NestedAttributeObject{
					Attributes: map[string]datasourceschema.Attribute{
						"id":    datasourceschema.StringAttribute{Computed: true, Description: "The ID of the column."},
						"name":  datasourceschema.StringAttribute{Computed: true, Description: "The name of the column."},
						"order": datasourceschema.Int64Attribute{Computed: true, Description: "The position of the column on the board."},
						"mappings": datasourceschema.SetNestedAttribute{
							Computed:    true,
							Description: "The work item type states that belong to the column.",
							NestedObject: datasourceschema.NestedAttributeObject{
								Attributes: map[string]datasourceschema.Attribute{
									"work_item_type": datasourceschema.StringAttribute{Computed: true, Description: "The name of the work item type."},
									"state":          datasourceschema.StringAttribute{Computed: true, Description: "The state of the work item type that the column stands for."},
								},
							},
						},
					},
				},
			},
			"is_customized": datasourceschema.BoolAttribute{
				Computed:    true,
				Description: "Whether the team's taskboard columns are customized (true) or the process defaults (false).",
			},
			"is_valid": datasourceschema.BoolAttribute{
				Computed:    true,
				Description: "Whether every work item type and state the columns reference is valid.",
			},
			"validation_message": datasourceschema.StringAttribute{
				Computed:    true,
				Description: "The reason the columns are invalid, when `is_valid` is false.",
			},
		},
	}
}
