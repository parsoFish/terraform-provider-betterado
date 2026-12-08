package work

import (
	"context"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var teamMemberCapacityUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func teamMemberCapacityUUIDValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(teamMemberCapacityUUIDPattern, "must be a valid UUID")}
}

// teamMemberCapacityTimestampValidator accepts an RFC 3339 timestamp.
type teamMemberCapacityTimestampValidator struct{}

func (teamMemberCapacityTimestampValidator) Description(context.Context) string {
	return "value must be an RFC 3339 timestamp, for example 2026-12-07T00:00:00Z"
}

func (v teamMemberCapacityTimestampValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (teamMemberCapacityTimestampValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timestamp",
			"The value must be an RFC 3339 timestamp, for example 2026-12-07T00:00:00Z: "+err.Error())
	}
}

const (
	teamMemberCapacityDescription = "Adopts the capacity a team member already has in one iteration of a team when it is created, recording it, " +
		"and puts the recorded capacity back when it is destroyed (a member who had none is reset to none); a resource that was imported has " +
		"no record, so destroying it leaves the capacity as it is. The resource manages the hours per day the member can work on each " +
		"activity and the days they are off. The member must already belong to the team and the iteration must already be " +
		"one of the team's iterations."
	teamMemberCapacityActivityDescription = "The activities the member can work on, with the hours per day for each. Omit to leave the member with no activities."
	teamMemberCapacityDaysOffDescription  = "The days the member is off, as date ranges inside the iteration. Omit to leave the member with no days off."
)

func teamMemberCapacityActivityNested() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name": schema.StringAttribute{
			Required:    true,
			Description: "The activity, for example `Development`, `Testing` or `Design`.",
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"capacity_per_day": schema.Float64Attribute{
			Required:    true,
			Description: "The hours per day the member can work on the activity.",
			Validators:  []validator.Float64{float64validator.AtLeast(0)},
		},
	}
}

func teamMemberCapacityDayOffNested() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"start": schema.StringAttribute{
			Required:    true,
			Description: "The start of the day off, as an RFC 3339 timestamp.",
			Validators:  []validator.String{teamMemberCapacityTimestampValidator{}},
		},
		"end": schema.StringAttribute{
			Required:    true,
			Description: "The end of the day off, as an RFC 3339 timestamp.",
			Validators:  []validator.String{teamMemberCapacityTimestampValidator{}},
		},
	}
}

func teamMemberCapacityResourceSchema() schema.Schema {
	return schema.Schema{
		Description: teamMemberCapacityDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project_id>/<team_id>/<iteration_id>/<team_member_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project. Changing it forces a new resource.",
				Validators:    teamMemberCapacityUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team. Changing it forces a new resource.",
				Validators:    teamMemberCapacityUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"iteration_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the iteration, one of the team's iterations. Changing it forces a new resource.",
				Validators:    teamMemberCapacityUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_member_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the member's identity. Changing it forces a new resource.",
				Validators:    teamMemberCapacityUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"activities": schema.SetNestedAttribute{
				Optional:    true,
				Description: teamMemberCapacityActivityDescription,
				NestedObject: schema.NestedAttributeObject{
					Attributes: teamMemberCapacityActivityNested(),
				},
			},
			"days_off": schema.SetNestedAttribute{
				Optional:    true,
				Description: teamMemberCapacityDaysOffDescription,
				NestedObject: schema.NestedAttributeObject{
					Attributes: teamMemberCapacityDayOffNested(),
				},
			},
			"team_member": schema.SingleNestedAttribute{
				Computed:      true,
				Description:   "The identity of the member, as the service returns it with the capacity.",
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes: map[string]schema.Attribute{
					"id":                   schema.StringAttribute{Computed: true, Description: "The id of the member's identity."},
					"display_name":         schema.StringAttribute{Computed: true, Description: "The display name of the member."},
					"descriptor":           schema.StringAttribute{Computed: true, Description: "The subject descriptor of the member."},
					"is_deleted_in_origin": schema.BoolAttribute{Computed: true, Description: "Whether the identity has been deleted in its origin directory."},
				},
			},
		},
	}
}

func teamMemberCapacityDataSourceSchema() datasourceschema.Schema {
	return datasourceschema.Schema{
		Description: "Use this data source to read one team member's capacity in one iteration of a team: the hours per day for each activity and the days off. Reading a member with no capacity set is an error.",
		Attributes: map[string]datasourceschema.Attribute{
			"id": datasourceschema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<team_id>/<iteration_id>/<team_member_id>`.",
			},
			"project_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  teamMemberCapacityUUIDValidators(),
			},
			"team_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team.",
				Validators:  teamMemberCapacityUUIDValidators(),
			},
			"iteration_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the iteration.",
				Validators:  teamMemberCapacityUUIDValidators(),
			},
			"team_member_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The id of the member's identity.",
				Validators:  teamMemberCapacityUUIDValidators(),
			},
			"activities": datasourceschema.SetNestedAttribute{
				Computed:    true,
				Description: "The activities the member works on, with the hours per day for each.",
				NestedObject: datasourceschema.NestedAttributeObject{
					Attributes: map[string]datasourceschema.Attribute{
						"name":             datasourceschema.StringAttribute{Computed: true, Description: "The activity."},
						"capacity_per_day": datasourceschema.Float64Attribute{Computed: true, Description: "The hours per day for the activity."},
					},
				},
			},
			"days_off": datasourceschema.SetNestedAttribute{
				Computed:    true,
				Description: "The days the member is off.",
				NestedObject: datasourceschema.NestedAttributeObject{
					Attributes: map[string]datasourceschema.Attribute{
						"start": datasourceschema.StringAttribute{Computed: true, Description: "The start of the day off, as an RFC 3339 timestamp."},
						"end":   datasourceschema.StringAttribute{Computed: true, Description: "The end of the day off, as an RFC 3339 timestamp."},
					},
				},
			},
			"team_member": datasourceschema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity of the member, as the service returns it with the capacity.",
				Attributes: map[string]datasourceschema.Attribute{
					"id":                   datasourceschema.StringAttribute{Computed: true, Description: "The id of the member's identity."},
					"display_name":         datasourceschema.StringAttribute{Computed: true, Description: "The display name of the member."},
					"descriptor":           datasourceschema.StringAttribute{Computed: true, Description: "The subject descriptor of the member."},
					"is_deleted_in_origin": datasourceschema.BoolAttribute{Computed: true, Description: "Whether the identity has been deleted in its origin directory."},
				},
			},
		},
	}
}
