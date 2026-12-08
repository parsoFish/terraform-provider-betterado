package work

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var boardRowsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

const (
	boardRowsResourceDescription = "Manages the swimlanes (rows) of one board of one Azure DevOps team. " +
		"Every board has swimlanes from the day it is created, so creating the resource adopts them: it records the swimlanes the board has " +
		"and replaces the set with the one in the configuration. Destroying the resource puts the recorded swimlanes back " +
		"(a resource that was imported has no record and leaves the swimlanes as they are). " +
		"The board's default lane is the row without a name: it always exists and cannot be named or removed, but it can be " +
		"moved among the others and given a colour."
	boardRowsDataSourceDescription = "Use this data source to read the swimlanes (rows) of one board of an Azure DevOps team."
	boardRowsBoardDescription      = "The name or the id of the board, for example `Stories`. Changing it forces a new resource."
	boardRowsRowsDescription       = "The swimlanes, top to bottom. The default lane is the row with no name."
)

func boardRowsUUIDValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(boardRowsUUIDPattern, "must be a valid UUID")}
}

func boardRowsResourceSchema() schema.Schema {
	return schema.Schema{
		Description: boardRowsResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project_id>/<team_id>/<board>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project. Changing it forces a new resource.",
				Validators:    boardRowsUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team. Changing it forces a new resource.",
				Validators:    boardRowsUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"board": schema.StringAttribute{
				Required:      true,
				Description:   boardRowsBoardDescription,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"rows": schema.ListNestedAttribute{
				Required:    true,
				Description: boardRowsRowsDescription,
				Validators:  []validator.List{boardRowsLayoutValidator{}},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the swimlane (the empty GUID for the default lane). A named swimlane keeps its id when an update renames it.",
						},
						"name": schema.StringAttribute{
							Optional:    true,
							Description: "The name of the swimlane. Leave it out for the board's default lane.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"color": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "The colour of the swimlane. Omit to let the service choose.",
						},
					},
				},
			},
		},
	}
}

func boardRowsDataSourceSchema() datasourceschema.Schema {
	return datasourceschema.Schema{
		Description: boardRowsDataSourceDescription,
		Attributes: map[string]datasourceschema.Attribute{
			"id": datasourceschema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<team_id>/<board>`.",
			},
			"project_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  boardRowsUUIDValidators(),
			},
			"team_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team.",
				Validators:  boardRowsUUIDValidators(),
			},
			"board": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The name or the id of the board, for example `Stories`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"rows": datasourceschema.ListNestedAttribute{
				Computed:    true,
				Description: "The swimlanes, top to bottom. The default lane is the row with no name.",
				NestedObject: datasourceschema.NestedAttributeObject{
					Attributes: map[string]datasourceschema.Attribute{
						"id":    datasourceschema.StringAttribute{Computed: true, Description: "The ID of the swimlane (the empty GUID for the default lane)."},
						"name":  datasourceschema.StringAttribute{Computed: true, Description: "The name of the swimlane; null for the default lane."},
						"color": datasourceschema.StringAttribute{Computed: true, Description: "The colour of the swimlane."},
					},
				},
			},
		},
	}
}
