package work

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

// teamIterationDaysOffModel is the state of betterado_team_iteration_days_off.
type teamIterationDaysOffModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	TeamID      types.String `tfsdk:"team_id"`
	IterationID types.String `tfsdk:"iteration_id"`
	DaysOff     types.Set    `tfsdk:"days_off"`
}

type teamIterationDaysOffRangeModel struct {
	Start types.String `tfsdk:"start"`
	End   types.String `tfsdk:"end"`
}

var teamIterationDaysOffRangeAttrTypes = map[string]attr.Type{
	"start": types.StringType,
	"end":   types.StringType,
}

// teamIterationDaysOffRange is one range of days off, in UTC.
type teamIterationDaysOffRange struct {
	Start time.Time
	End   time.Time
}

func teamIterationDaysOffResourceID(projectID, teamID, iterationID string) string {
	return strings.Join([]string{projectID, teamID, iterationID}, "/")
}

// teamIterationDaysOffParseImportID splits "<project_id>/<team_id>/<iteration_id>".
func teamIterationDaysOffParseImportID(id string) (projectID, teamID, iterationID string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 3 {
		return "", "", "", fmt.Errorf("expected \"<project_id>/<team_id>/<iteration_id>\", got %q", id)
	}
	for i, label := range []string{"project_id", "team_id", "iteration_id"} {
		if !boardChartUUIDPattern.MatchString(parts[i]) {
			return "", "", "", fmt.Errorf("the %s part of %q must be a UUID", label, id)
		}
	}
	return parts[0], parts[1], parts[2], nil
}

// teamIterationDaysOffParseIteration parses the iteration id for the SDK call.
func teamIterationDaysOffParseIteration(id string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("iteration_id %q is not a UUID: %w", id, err)
	}
	return parsed, nil
}

// teamIterationDaysOffFromSet reads the ranges the plan asks for, in start order.
func teamIterationDaysOffFromSet(ctx context.Context, set types.Set) ([]teamIterationDaysOffRange, diag.Diagnostics) {
	var diags diag.Diagnostics
	if set.IsNull() || set.IsUnknown() {
		return []teamIterationDaysOffRange{}, diags
	}
	var models []teamIterationDaysOffRangeModel
	diags.Append(set.ElementsAs(ctx, &models, false)...)
	if diags.HasError() {
		return nil, diags
	}
	out := make([]teamIterationDaysOffRange, 0, len(models))
	for _, m := range models {
		start, err := boardChartUTCTimestamp(m.Start.ValueString())
		if err != nil {
			diags.AddError("Invalid days_off", "start: "+err.Error())
			continue
		}
		end, err := boardChartUTCTimestamp(m.End.ValueString())
		if err != nil {
			diags.AddError("Invalid days_off", "end: "+err.Error())
			continue
		}
		out = append(out, teamIterationDaysOffRange{Start: start.UTC(), End: end.UTC()})
	}
	teamIterationDaysOffSort(out)
	return out, diags
}

func teamIterationDaysOffSort(ranges []teamIterationDaysOffRange) {
	sort.SliceStable(ranges, func(i, j int) bool {
		if !ranges[i].Start.Equal(ranges[j].Start) {
			return ranges[i].Start.Before(ranges[j].Start)
		}
		return ranges[i].End.Before(ranges[j].End)
	})
}

// teamIterationDaysOffFromAPI reads what the service returned, in start order.
func teamIterationDaysOffFromAPI(got *work.TeamSettingsDaysOff) ([]teamIterationDaysOffRange, error) {
	if got == nil || got.DaysOff == nil {
		return nil, fmt.Errorf("the response carries no daysOff list")
	}
	out := make([]teamIterationDaysOffRange, 0, len(*got.DaysOff))
	for i, r := range *got.DaysOff {
		if r.Start == nil || r.End == nil {
			return nil, fmt.Errorf("days off range %d has no start or end", i)
		}
		out = append(out, teamIterationDaysOffRange{Start: r.Start.Time.UTC(), End: r.End.Time.UTC()})
	}
	teamIterationDaysOffSort(out)
	return out, nil
}

// teamIterationDaysOffIfReadable is teamIterationDaysOffFromAPI for a caller that keeps waiting
// when the response does not show the list yet.
func teamIterationDaysOffIfReadable(got *work.TeamSettingsDaysOff) ([]teamIterationDaysOffRange, bool) {
	ranges, err := teamIterationDaysOffFromAPI(got)
	return ranges, err == nil
}

// teamIterationDaysOffPatch is the body of the PATCH: the whole list, which replaces the days off.
func teamIterationDaysOffPatch(ranges []teamIterationDaysOffRange) *work.TeamSettingsDaysOffPatch {
	list := make([]work.DateRange, 0, len(ranges))
	for _, r := range ranges {
		start, end := azuredevops.Time{Time: r.Start}, azuredevops.Time{Time: r.End}
		list = append(list, work.DateRange{Start: &start, End: &end})
	}
	return &work.TeamSettingsDaysOffPatch{DaysOff: &list}
}

func teamIterationDaysOffEqual(a, b []teamIterationDaysOffRange) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Start.Equal(b[i].Start) || !a[i].End.Equal(b[i].End) {
			return false
		}
	}
	return true
}

// teamIterationDaysOffToSet builds the days_off set of the state.
func teamIterationDaysOffToSet(ranges []teamIterationDaysOffRange) (types.Set, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: teamIterationDaysOffRangeAttrTypes}
	elems := make([]attr.Value, 0, len(ranges))
	for _, r := range ranges {
		obj, diags := types.ObjectValue(teamIterationDaysOffRangeAttrTypes, map[string]attr.Value{
			"start": types.StringValue(r.Start.UTC().Format(time.RFC3339)),
			"end":   types.StringValue(r.End.UTC().Format(time.RFC3339)),
		})
		if diags.HasError() {
			return types.SetNull(elemType), diags
		}
		elems = append(elems, obj)
	}
	return types.SetValue(elemType, elems)
}
