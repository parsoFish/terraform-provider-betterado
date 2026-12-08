package work

import (
	"context"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var teamIterationCapacityUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func teamIterationCapacityUUIDValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(teamIterationCapacityUUIDPattern, "must be a valid UUID")}
}

// teamIterationCapacityTimestampValidator accepts an RFC 3339 timestamp.
type teamIterationCapacityTimestampValidator struct{}

func (teamIterationCapacityTimestampValidator) Description(context.Context) string {
	return "value must be an RFC 3339 timestamp, for example 2026-12-07T00:00:00Z"
}

func (v teamIterationCapacityTimestampValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (teamIterationCapacityTimestampValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timestamp",
			"The value must be an RFC 3339 timestamp, for example 2026-12-07T00:00:00Z: "+err.Error())
	}
}

// teamIterationCapacityNonNegativeValidator rejects a negative number of hours.
type teamIterationCapacityNonNegativeValidator struct{}

func (teamIterationCapacityNonNegativeValidator) Description(context.Context) string {
	return "value must be zero or more"
}

func (v teamIterationCapacityNonNegativeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (teamIterationCapacityNonNegativeValidator) ValidateFloat64(_ context.Context, req validator.Float64Request, resp *validator.Float64Response) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if req.ConfigValue.ValueFloat64() < 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid capacity", "The hours per day must be zero or more.")
	}
}

const (
	teamIterationCapacityDescription = "Adopts the capacity an iteration of a team already has when it is created, recording what every member holds, " +
		"and puts the recorded capacity back when it is destroyed; a resource that was imported has no record, so destroying it " +
		"leaves the capacities as they are. The resource manages the whole capacity of the iteration: every member's activities " +
		"(hours per day) and days off, written in one authoritative replace. Members of the team that the resource does not list " +
		"are reset to no capacity while it exists. Do not manage the same iteration with `betterado_team_member_capacity`: " +
		"the two would overwrite each other. The members must already belong to the team and the iteration must already be " +
		"one of the team's iterations."
	teamIterationCapacityMembersDescription = "The capacity of each member, written together. A member of the team that is not listed has no capacity in the iteration."
)

func teamIterationCapacityActivityNested() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name": schema.StringAttribute{
			Required:    true,
			Description: "The activity, for example `Development`, `Testing` or `Design`.",
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"capacity_per_day": schema.Float64Attribute{
			Required:    true,
			Description: "The hours per day the member can work on the activity.",
			Validators:  []validator.Float64{teamIterationCapacityNonNegativeValidator{}},
		},
	}
}

func teamIterationCapacityDayOffNested() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"start": schema.StringAttribute{
			Required:    true,
			Description: "The start of the day off, as an RFC 3339 timestamp.",
			Validators:  []validator.String{teamIterationCapacityTimestampValidator{}},
		},
		"end": schema.StringAttribute{
			Required:    true,
			Description: "The end of the day off, as an RFC 3339 timestamp.",
			Validators:  []validator.String{teamIterationCapacityTimestampValidator{}},
		},
	}
}

func teamIterationCapacityResourceSchema() schema.Schema {
	return schema.Schema{
		Description: teamIterationCapacityDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project_id>/<team_id>/<iteration_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the project. Changing it forces a new resource.",
				Validators:    teamIterationCapacityUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the team. Changing it forces a new resource.",
				Validators:    teamIterationCapacityUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"iteration_id": schema.StringAttribute{
				Required:      true,
				Description:   "The UUID of the iteration, one of the team's iterations. Changing it forces a new resource.",
				Validators:    teamIterationCapacityUUIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"team_members": schema.SetNestedAttribute{
				Required:    true,
				Description: teamIterationCapacityMembersDescription,
				Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"team_member_id": schema.StringAttribute{
							Required:    true,
							Description: "The id of the member's identity. Each member is listed once.",
							Validators:  teamIterationCapacityUUIDValidators(),
						},
						"activities": schema.SetNestedAttribute{
							Optional:    true,
							Description: "The activities the member can work on, with the hours per day for each. Omit to leave the member with no activities.",
							Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
							NestedObject: schema.NestedAttributeObject{
								Attributes: teamIterationCapacityActivityNested(),
							},
						},
						"days_off": schema.SetNestedAttribute{
							Optional:    true,
							Description: "The days the member is off, as date ranges inside the iteration. Omit to leave the member with no days off.",
							Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
							NestedObject: schema.NestedAttributeObject{
								Attributes: teamIterationCapacityDayOffNested(),
							},
						},
					},
				},
			},
			"total_capacity_per_day": schema.Float64Attribute{
				Computed:    true,
				Description: "The total hours per day of the team in the iteration, as the service sums them.",
			},
			"total_days_off": schema.Int64Attribute{
				Computed:    true,
				Description: "The total number of days off of the team in the iteration, as the service counts them.",
			},
		},
	}
}

func teamIterationCapacityDataSourceSchema() datasourceschema.Schema {
	return datasourceschema.Schema{
		Description: "Use this data source to read the capacity of every member of a team in one iteration, with the totals the service computes for the team. " +
			"The service lists every member of the team; a member with no capacity has no activities and no days off.",
		Attributes: map[string]datasourceschema.Attribute{
			"id": datasourceschema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<team_id>/<iteration_id>`.",
			},
			"project_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  teamIterationCapacityUUIDValidators(),
			},
			"team_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team.",
				Validators:  teamIterationCapacityUUIDValidators(),
			},
			"iteration_id": datasourceschema.StringAttribute{
				Required:    true,
				Description: "The UUID of the iteration.",
				Validators:  teamIterationCapacityUUIDValidators(),
			},
			"team_members": datasourceschema.SetNestedAttribute{
				Computed:    true,
				Description: "The capacity of each member of the team in the iteration.",
				NestedObject: datasourceschema.NestedAttributeObject{
					Attributes: map[string]datasourceschema.Attribute{
						"team_member_id": datasourceschema.StringAttribute{Computed: true, Description: "The id of the member's identity."},
						"display_name":   datasourceschema.StringAttribute{Computed: true, Description: "The display name of the member."},
						"descriptor":     datasourceschema.StringAttribute{Computed: true, Description: "The subject descriptor of the member."},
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
					},
				},
			},
			"total_capacity_per_day": datasourceschema.Float64Attribute{
				Computed:    true,
				Description: "The total hours per day of the team in the iteration, as the service sums them.",
			},
			"total_days_off": datasourceschema.Int64Attribute{
				Computed:    true,
				Description: "The total number of days off of the team in the iteration, as the service counts them.",
			},
		},
	}
}
