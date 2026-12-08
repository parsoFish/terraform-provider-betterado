package work

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

var boardColumnsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

const (
	boardColumnsResourceDescription = "Manages the columns of one board of one Azure DevOps team: their order, type, work-in-progress limit, " +
		"split into doing and done, definition of done and which state of each work item type each column stands for. " +
		"Every board has columns from the day it is created, so creating the resource adopts them: it records the columns the board has " +
		"and replaces the set with the one in the configuration (the first column must be incoming and the last outgoing). " +
		"Destroying the resource puts the recorded columns back, which the service can refuse while a column the resource added holds work items (the error then says so) " +
		"(a resource that was imported has no record and leaves the columns as they are)."
	boardColumnsDataSourceDescription = "Use this data source to read the columns of one board of an Azure DevOps team."
	boardColumnsBoardDescription      = "The name or the id of the board, for example `Stories`. Changing it forces a new resource."
	boardColumnsColumnsDescription    = "The board columns, in board order. The first column is `incoming`, the last `outgoing`, every other `inProgress`."
)

func boardColumnsUUIDValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(boardColumnsUUIDPattern, "must be a valid UUID")}
}

func boardColumnsTypeValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(
		string(azwork.BoardColumnTypeValues.Incoming),
		string(azwork.BoardColumnTypeValues.InProgress),
		string(azwork.BoardColumnTypeValues.Outgoing),
	)}
}

func boardColumnsResourceSchema() schema.Schema {
	return schema.Schema{
		Description: boardColumnsResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project_id>/<team_id>/<board>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project. Changing it forces a new resource.",
				Validators:    boardColumnsUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team. Changing it forces a new resource.",
				Validators:    boardColumnsUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"board": schema.StringAttribute{
				Required:      true,
				Description:   boardColumnsBoardDescription,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"columns": schema.ListNestedAttribute{
				Required:    true,
				Description: boardColumnsColumnsDescription,
				Validators:  []validator.List{boardColumnsLayoutValidator{}},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the column. A column keeps its id when an update renames it.",
						},
						"name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the column.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"column_type": schema.StringAttribute{
							Required:    true,
							Description: "The type of the column: `incoming`, `inProgress` or `outgoing`.",
							Validators:  boardColumnsTypeValidators(),
						},
						"item_limit": schema.Int64Attribute{
							Optional:    true,
							Computed:    true,
							Description: "The work-in-progress limit of the column. Omit to let the service choose.",
							Validators:  []validator.Int64{int64validator.AtLeast(0)},
						},
						"is_split": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Whether the column is split into doing and done. Only an `inProgress` column can be split.",
						},
						"description": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "The definition of done of the column.",
						},
						"state_mappings": schema.MapAttribute{
							Optional:    true,
							Computed:    true,
							ElementType: types.StringType,
							Description: "The state each work item type takes when a card moves into the column, keyed by work item type name, for example `{ \"User Story\" = \"Active\" }`.",
						},
					},
				},
			},
		},
	}
}

func boardColumnsDataSourceSchema() datasourceschema.Schema {
	return datasourceschema.Schema{
		Description: boardColumnsDataSourceDescription,
		Attributes: map[string]datasourceschema.Attribute{
			"id": datasourceschema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<team_id>/<board>`.",
			},
			"project_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  boardColumnsUUIDValidators(),
			},
			"team_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team.",
				Validators:  boardColumnsUUIDValidators(),
			},
			"board": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The name or the id of the board, for example `Stories`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"columns": datasourceschema.ListNestedAttribute{
				Computed:    true,
				Description: "The board columns, in board order.",
				NestedObject: datasourceschema.NestedAttributeObject{
					Attributes: map[string]datasourceschema.Attribute{
						"id":             datasourceschema.StringAttribute{Computed: true, Description: "The ID of the column."},
						"name":           datasourceschema.StringAttribute{Computed: true, Description: "The name of the column."},
						"column_type":    datasourceschema.StringAttribute{Computed: true, Description: "The type of the column: `incoming`, `inProgress` or `outgoing`."},
						"item_limit":     datasourceschema.Int64Attribute{Computed: true, Description: "The work-in-progress limit of the column."},
						"is_split":       datasourceschema.BoolAttribute{Computed: true, Description: "Whether the column is split into doing and done."},
						"description":    datasourceschema.StringAttribute{Computed: true, Description: "The definition of done of the column."},
						"state_mappings": datasourceschema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The state each work item type takes in the column, keyed by work item type name."},
					},
				},
			},
		},
	}
}
