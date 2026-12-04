package build

// resource_build_definition_framework_schedules.go — the scheduled-build trigger of
// betterado_build_definition: the `schedules` block, its expand (model -> API) and flatten
// (API -> model).
//
// The API carries all schedules in one trigger of type "schedule" whose `schedules` array holds
// one entry per `schedules` block. days_to_build is a flags enum: the request sends the sum of
// the day bits, the response may come back as that number or as the enum's name list.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

const (
	// bdFwScheduleDefaultTimeZoneID is the schedules.time_zone_id default.
	bdFwScheduleDefaultTimeZoneID = "UTC"
	// bdFwScheduleAllDays is the days flag value of every day of the week.
	bdFwScheduleAllDays = 127
)

var (
	bdFwScheduleObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"branch_filter":              bdFwFilterListType,
		"days_to_build":              types.SetType{ElemType: types.StringType},
		"schedule_only_with_changes": types.BoolType,
		"start_hours":                types.Int64Type,
		"start_minutes":              types.Int64Type,
		"time_zone_id":               types.StringType,
		"schedule_job_id":            types.StringType,
	}}
	// bdFwScheduleDayBitsByName maps the lower-case enum names the service returns, and their
	// abbreviations, to the flag bit.
	bdFwScheduleDayBitsByName = map[string]int{
		"mon": 1, "monday": 1, "tue": 1 << 1, "tuesday": 1 << 1, "wed": 1 << 2, "wednesday": 1 << 2,
		"thu": 1 << 3, "thursday": 1 << 3, "fri": 1 << 4, "friday": 1 << 4,
		"sat": 1 << 5, "saturday": 1 << 5, "sun": 1 << 6, "sunday": 1 << 6,
	}
	// bdFwScheduleDayBits maps the day names accepted in days_to_build to their flag bit.
	bdFwScheduleDayBits = map[string]int{
		"Mon": 1, "Tue": 1 << 1, "Wed": 1 << 2, "Thu": 1 << 3, "Fri": 1 << 4, "Sat": 1 << 5, "Sun": 1 << 6,
	}
)

type buildDefinitionScheduleModel struct {
	BranchFilter            types.List   `tfsdk:"branch_filter"`
	DaysToBuild             types.Set    `tfsdk:"days_to_build"`
	ScheduleOnlyWithChanges types.Bool   `tfsdk:"schedule_only_with_changes"`
	StartHours              types.Int64  `tfsdk:"start_hours"`
	StartMinutes            types.Int64  `tfsdk:"start_minutes"`
	TimeZoneID              types.String `tfsdk:"time_zone_id"`
	ScheduleJobID           types.String `tfsdk:"schedule_job_id"`
}

// bdFwScheduleTimeZoneIDs lists the time zone identifiers the service accepts (the ones the
// definition editor offers), sorted.
func bdFwScheduleTimeZoneIDs() []string {
	ids := make([]string, 0, len(IDToTimeZones))
	for id := range IDToTimeZones {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// bdFwSchedulesBlock describes the schedules block.
func bdFwSchedulesBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "A scheduled build trigger: queue the definition at a fixed time on the chosen days. One block per schedule.",
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"days_to_build": schema.SetAttribute{
					Required:    true,
					ElementType: types.StringType,
					Description: "The days of the week the schedule runs: any of `Mon`, `Tue`, `Wed`, `Thu`, `Fri`, `Sat`, `Sun`.",
					Validators: []validator.Set{
						setvalidator.SizeAtLeast(1),
						setvalidator.ValueStringsAre(stringvalidator.OneOf("Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun")),
					},
				},
				"schedule_only_with_changes": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether the schedule only queues a build when the source changed since the last scheduled build. Defaults to `true`.",
					Default:     bdFwStaticBool(true),
				},
				"start_hours": schema.Int64Attribute{
					Optional:    true,
					Computed:    true,
					Description: "The hour of the day (0-23, in the schedule's time zone) the build starts. Defaults to `0`.",
					Default:     bdFwStaticInt64(0),
					Validators:  []validator.Int64{int64validator.Between(0, 23)},
				},
				"start_minutes": schema.Int64Attribute{
					Optional:    true,
					Computed:    true,
					Description: "The minute of the hour (0-59) the build starts. Defaults to `0`.",
					Default:     bdFwStaticInt64(0),
					Validators:  []validator.Int64{int64validator.Between(0, 59)},
				},
				"time_zone_id": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The Windows time zone identifier the start time is read in, for example `UTC` or `Pacific Standard Time`. Defaults to `UTC`.",
					Default:     bdFwStaticString(bdFwScheduleDefaultTimeZoneID),
					Validators:  []validator.String{stringvalidator.OneOf(bdFwScheduleTimeZoneIDs()...)},
				},
				"schedule_job_id": schema.StringAttribute{
					Computed:    true,
					Description: "The ID of the service job that queues the scheduled build. Assigned by the service.",
				},
			},
			Blocks: map[string]schema.Block{
				"branch_filter": bdFwRequiredFilterBlock("The branches the schedule builds, as include and exclude patterns. The service rejects a schedule without one."),
			},
		},
	}
}

// ── Expand ───────────────────────────────────────────────────────────────────

// expandBdFwScheduleTrigger builds the single schedule trigger holding every schedules block.
// It returns nil when there is no schedule.
func expandBdFwScheduleTrigger(ctx context.Context, list types.List) (map[string]interface{}, error) {
	if !bdFwKnown(list) {
		return nil, nil
	}
	var schedules []buildDefinitionScheduleModel
	if diags := list.ElementsAs(ctx, &schedules, false); diags.HasError() {
		return nil, fmt.Errorf("expanding schedules: %s", diags)
	}
	if len(schedules) == 0 {
		return nil, nil
	}
	out := make([]interface{}, 0, len(schedules))
	for i, s := range schedules {
		days, err := bdFwScheduleDaysFlag(ctx, s.DaysToBuild)
		if err != nil {
			return nil, fmt.Errorf("schedules[%d]: %w", i, err)
		}
		timeZone := s.TimeZoneID.ValueString()
		if !bdFwKnown(s.TimeZoneID) || timeZone == "" {
			timeZone = bdFwScheduleDefaultTimeZoneID
		}
		out = append(out, map[string]interface{}{
			"branchFilters":           expandBdFwFilters(ctx, s.BranchFilter),
			"daysToBuild":             days,
			"scheduleOnlyWithChanges": s.ScheduleOnlyWithChanges.IsNull() || s.ScheduleOnlyWithChanges.IsUnknown() || s.ScheduleOnlyWithChanges.ValueBool(),
			"startHours":              int(s.StartHours.ValueInt64()),
			"startMinutes":            int(s.StartMinutes.ValueInt64()),
			"timeZoneId":              timeZone,
			// scheduleJobId is left out: the service assigns it.
		})
	}
	return map[string]interface{}{
		"triggerType": string(build.DefinitionTriggerTypeValues.Schedule),
		"schedules":   out,
	}, nil
}

// bdFwScheduleDaysFlag sums the day bits of a days_to_build set.
func bdFwScheduleDaysFlag(ctx context.Context, set types.Set) (int, error) {
	if !bdFwKnown(set) {
		return 0, fmt.Errorf("days_to_build is not set")
	}
	var days []string
	if diags := set.ElementsAs(ctx, &days, false); diags.HasError() {
		return 0, fmt.Errorf("reading days_to_build: %s", diags)
	}
	flag := 0
	for _, d := range days {
		bit, ok := bdFwScheduleDayBits[d]
		if !ok {
			return 0, fmt.Errorf("unknown day %q in days_to_build", d)
		}
		flag |= bit
	}
	return flag, nil
}

// ── Flatten ──────────────────────────────────────────────────────────────────

// bdFwFlattenScheduleTrigger maps the schedules of one schedule trigger.
func bdFwFlattenScheduleTrigger(ctx context.Context, ms map[string]interface{}) ([]buildDefinitionScheduleModel, error) {
	raw, _ := ms["schedules"].([]interface{})
	out := make([]buildDefinitionScheduleModel, 0, len(raw))
	for i, item := range raw {
		sm, ok := item.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("schedule %d of the schedule trigger is not an object", i)
		}
		days, err := bdFwScheduleDaysFromAPI(sm["daysToBuild"])
		if err != nil {
			return nil, fmt.Errorf("schedule %d: %w", i, err)
		}
		daySet, diags := types.SetValueFrom(ctx, types.StringType, days)
		if diags.HasError() {
			return nil, fmt.Errorf("schedule %d days_to_build: %s", i, diags)
		}
		filters, err := bdFwFlattenFilters(ctx, sm["branchFilters"], bdFwFilterObjType, bdFwFilterListType)
		if err != nil {
			return nil, fmt.Errorf("schedule %d branch_filter: %w", i, err)
		}
		onlyWithChanges, _ := sm["scheduleOnlyWithChanges"].(bool)
		hours, _ := bdFwJSONInt(sm["startHours"])
		minutes, _ := bdFwJSONInt(sm["startMinutes"])
		timeZone, _ := sm["timeZoneId"].(string)
		jobID := types.StringNull()
		if s, ok := sm["scheduleJobId"].(string); ok && s != "" {
			jobID = types.StringValue(s)
		}
		out = append(out, buildDefinitionScheduleModel{
			BranchFilter:            filters,
			DaysToBuild:             daySet,
			ScheduleOnlyWithChanges: types.BoolValue(onlyWithChanges),
			StartHours:              types.Int64Value(hours),
			StartMinutes:            types.Int64Value(minutes),
			TimeZoneID:              types.StringValue(timeZone),
			ScheduleJobID:           jobID,
		})
	}
	return out, nil
}

// bdFwScheduleDaysFromAPI reads daysToBuild: the flag number, or the enum's name list
// ("monday, tuesday", "all", "none").
func bdFwScheduleDaysFromAPI(raw interface{}) ([]string, error) {
	if n, ok := bdFwJSONInt(raw); ok {
		return bdFwScheduleDayNames(int(n)), nil
	}
	s, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("daysToBuild is neither a number nor a string: %v", raw)
	}
	flag := 0
	for _, part := range strings.Split(s, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		switch name {
		case "":
		case "all":
			flag |= bdFwScheduleAllDays
		case "none":
		default:
			bit, ok := bdFwScheduleDayBitsByName[name]
			if !ok {
				return nil, fmt.Errorf("unknown day %q in daysToBuild %q", part, s)
			}
			flag |= bit
		}
	}
	return bdFwScheduleDayNames(flag), nil
}

// bdFwScheduleDayNames lists the day names of a days flag, Monday first.
func bdFwScheduleDayNames(flag int) []string {
	names := []string{}
	for _, d := range Date {
		if flag&bdFwScheduleDayBits[d] != 0 {
			names = append(names, d)
		}
	}
	return names
}
