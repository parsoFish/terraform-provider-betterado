package work

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

// teamMemberCapacityModel is the state model shared by the
// betterado_team_member_capacity resource and data source.
type teamMemberCapacityModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	TeamID       types.String `tfsdk:"team_id"`
	IterationID  types.String `tfsdk:"iteration_id"`
	TeamMemberID types.String `tfsdk:"team_member_id"`
	Activities   types.Set    `tfsdk:"activities"`
	DaysOff      types.Set    `tfsdk:"days_off"`
	TeamMember   types.Object `tfsdk:"team_member"`
}

// teamMemberCapacityActivityModel is one element of `activities`.
type teamMemberCapacityActivityModel struct {
	Name           types.String  `tfsdk:"name"`
	CapacityPerDay types.Float64 `tfsdk:"capacity_per_day"`
}

// teamMemberCapacityDayOffModel is one element of `days_off`.
type teamMemberCapacityDayOffModel struct {
	Start types.String `tfsdk:"start"`
	End   types.String `tfsdk:"end"`
}

var (
	teamMemberCapacityActivityAttrTypes = map[string]attr.Type{
		"name":             types.StringType,
		"capacity_per_day": types.Float64Type,
	}
	teamMemberCapacityDayOffAttrTypes = map[string]attr.Type{
		"start": types.StringType,
		"end":   types.StringType,
	}
	teamMemberCapacityIdentityAttrTypes = map[string]attr.Type{
		"id":                   types.StringType,
		"display_name":         types.StringType,
		"descriptor":           types.StringType,
		"is_deleted_in_origin": types.BoolType,
	}
)

// teamMemberCapacityID is the resource id and the import id.
func teamMemberCapacityID(projectID, teamID, iterationID, memberID string) string {
	return strings.Join([]string{projectID, teamID, iterationID, memberID}, "/")
}

// teamMemberCapacityParseUUID parses a UUID argument of the capacity routes.
func teamMemberCapacityParseUUID(name, value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%s %q is not a valid UUID: %w", name, value, err)
	}
	return id, nil
}

// teamMemberCapacityKey is the route of one member's capacity in one iteration.
type teamMemberCapacityKey struct {
	project    string
	team       string
	iteration  uuid.UUID
	teamMember uuid.UUID
}

// teamMemberCapacityKeyOf builds the route of a model, validating the ids.
func teamMemberCapacityKeyOf(m *teamMemberCapacityModel) (teamMemberCapacityKey, error) {
	iteration, err := teamMemberCapacityParseUUID("iteration_id", m.IterationID.ValueString())
	if err != nil {
		return teamMemberCapacityKey{}, err
	}
	member, err := teamMemberCapacityParseUUID("team_member_id", m.TeamMemberID.ValueString())
	if err != nil {
		return teamMemberCapacityKey{}, err
	}
	return teamMemberCapacityKey{
		project:    m.ProjectID.ValueString(),
		team:       m.TeamID.ValueString(),
		iteration:  iteration,
		teamMember: member,
	}, nil
}

func (k teamMemberCapacityKey) getArgs() azwork.GetCapacityWithIdentityRefArgs {
	return azwork.GetCapacityWithIdentityRefArgs{
		Project:      &k.project,
		Team:         &k.team,
		IterationId:  &k.iteration,
		TeamMemberId: &k.teamMember,
	}
}

func (k teamMemberCapacityKey) updateArgs(patch *azwork.CapacityPatch) azwork.UpdateCapacityWithIdentityRefArgs {
	return azwork.UpdateCapacityWithIdentityRefArgs{
		Patch:        patch,
		Project:      &k.project,
		Team:         &k.team,
		IterationId:  &k.iteration,
		TeamMemberId: &k.teamMember,
	}
}

// teamMemberCapacityExpand builds the patch for a model. An absent days_off is
// sent as an empty list. The service rejects an empty activities list, so a
// model without activities is sent the one nameless zero-hour activity the
// service itself reports for a member with no activities.
func teamMemberCapacityExpand(ctx context.Context, m *teamMemberCapacityModel) (*azwork.CapacityPatch, diag.Diagnostics) {
	var diags diag.Diagnostics
	activities := []azwork.Activity{}
	if !m.Activities.IsNull() && !m.Activities.IsUnknown() {
		var elems []teamMemberCapacityActivityModel
		diags.Append(m.Activities.ElementsAs(ctx, &elems, false)...)
		for _, e := range elems {
			name := e.Name.ValueString()
			perDay := float32(e.CapacityPerDay.ValueFloat64())
			activities = append(activities, azwork.Activity{Name: &name, CapacityPerDay: &perDay})
		}
	}
	daysOff := []azwork.DateRange{}
	if !m.DaysOff.IsNull() && !m.DaysOff.IsUnknown() {
		var elems []teamMemberCapacityDayOffModel
		diags.Append(m.DaysOff.ElementsAs(ctx, &elems, false)...)
		for _, e := range elems {
			start, err := time.Parse(time.RFC3339, e.Start.ValueString())
			if err != nil {
				diags.AddError("Invalid days_off", fmt.Sprintf("start %q is not an RFC 3339 timestamp: %v", e.Start.ValueString(), err))
				continue
			}
			end, err := time.Parse(time.RFC3339, e.End.ValueString())
			if err != nil {
				diags.AddError("Invalid days_off", fmt.Sprintf("end %q is not an RFC 3339 timestamp: %v", e.End.ValueString(), err))
				continue
			}
			daysOff = append(daysOff, azwork.DateRange{
				Start: &azuredevops.Time{Time: start},
				End:   &azuredevops.Time{Time: end},
			})
		}
	}
	if diags.HasError() {
		return nil, diags
	}
	if len(activities) == 0 {
		activities = teamMemberCapacityNoActivities()
	}
	return &azwork.CapacityPatch{Activities: &activities, DaysOff: &daysOff}, diags
}

// teamMemberCapacityNoActivities is how the service spells "no activities": a
// single activity with no name and no hours.
func teamMemberCapacityNoActivities() []azwork.Activity {
	perDay := float32(0)
	return []azwork.Activity{{CapacityPerDay: &perDay}}
}

// teamMemberCapacityFloat converts the API's float32 to the nearest decimal
// float64, so 7.5 and 6.4 read back exactly as configured.
func teamMemberCapacityFloat(v float32) float64 {
	f, err := strconv.ParseFloat(strconv.FormatFloat(float64(v), 'g', -1, 32), 64)
	if err != nil {
		return float64(v)
	}
	return f
}

// teamMemberCapacityActivities returns the activities of a capacity by name.
func teamMemberCapacityActivities(c *azwork.TeamMemberCapacityIdentityRef) map[string]float64 {
	out := map[string]float64{}
	if c == nil || c.Activities == nil {
		return out
	}
	for _, a := range *c.Activities {
		if a.Name == nil || *a.Name == "" {
			continue
		}
		var perDay float64
		if a.CapacityPerDay != nil {
			perDay = teamMemberCapacityFloat(*a.CapacityPerDay)
		}
		out[*a.Name] = perDay
	}
	return out
}

// teamMemberCapacityRange is a day off as instants, for comparison.
type teamMemberCapacityRange struct{ start, end time.Time }

func teamMemberCapacityRanges(c *azwork.TeamMemberCapacityIdentityRef) []teamMemberCapacityRange {
	var out []teamMemberCapacityRange
	if c == nil || c.DaysOff == nil {
		return out
	}
	for _, d := range *c.DaysOff {
		if d.Start == nil || d.End == nil {
			continue
		}
		out = append(out, teamMemberCapacityRange{start: d.Start.Time.UTC(), end: d.End.Time.UTC()})
	}
	return out
}

// teamMemberCapacityWanted is what a write asked for, as comparable values.
type teamMemberCapacityWanted struct {
	activities map[string]float64
	daysOff    []teamMemberCapacityRange
}

func teamMemberCapacityWantedOf(patch *azwork.CapacityPatch) teamMemberCapacityWanted {
	w := teamMemberCapacityWanted{activities: map[string]float64{}}
	if patch == nil {
		return w
	}
	if patch.Activities != nil {
		for _, a := range *patch.Activities {
			if a.Name == nil || *a.Name == "" {
				continue
			}
			var perDay float64
			if a.CapacityPerDay != nil {
				perDay = teamMemberCapacityFloat(*a.CapacityPerDay)
			}
			w.activities[*a.Name] = perDay
		}
	}
	if patch.DaysOff != nil {
		for _, d := range *patch.DaysOff {
			w.daysOff = append(w.daysOff, teamMemberCapacityRange{start: d.Start.Time.UTC(), end: d.End.Time.UTC()})
		}
	}
	return w
}

// teamMemberCapacitySatisfied reports whether a capacity read back shows what
// was written.
func teamMemberCapacitySatisfied(want teamMemberCapacityWanted, got *azwork.TeamMemberCapacityIdentityRef) bool {
	if got == nil || got.TeamMember == nil || got.TeamMember.Id == nil {
		return false
	}
	gotActivities := teamMemberCapacityActivities(got)
	if len(gotActivities) != len(want.activities) {
		return false
	}
	for name, perDay := range want.activities {
		if v, ok := gotActivities[name]; !ok || v != perDay {
			return false
		}
	}
	gotRanges := teamMemberCapacityRanges(got)
	if len(gotRanges) != len(want.daysOff) {
		return false
	}
	less := func(r []teamMemberCapacityRange) func(i, j int) bool {
		return func(i, j int) bool {
			if !r[i].start.Equal(r[j].start) {
				return r[i].start.Before(r[j].start)
			}
			return r[i].end.Before(r[j].end)
		}
	}
	w := append([]teamMemberCapacityRange(nil), want.daysOff...)
	sort.Slice(w, less(w))
	sort.Slice(gotRanges, less(gotRanges))
	for i := range w {
		if !w[i].start.Equal(gotRanges[i].start) || !w[i].end.Equal(gotRanges[i].end) {
			return false
		}
	}
	return true
}

// teamMemberCapacityFlatten writes a capacity read from the service into the
// model. Date strings the configuration already holds for the same instant are
// kept as written, so a service that reformats a timestamp does not show a diff.
func teamMemberCapacityFlatten(ctx context.Context, c *azwork.TeamMemberCapacityIdentityRef, m *teamMemberCapacityModel) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(teamMemberCapacityID(
		m.ProjectID.ValueString(), m.TeamID.ValueString(), m.IterationID.ValueString(), m.TeamMemberID.ValueString(),
	))

	// activities: a stable order by name; an empty list is the same as unset.
	if c.Activities == nil || len(teamMemberCapacityActivities(c)) == 0 {
		m.Activities = types.SetNull(types.ObjectType{AttrTypes: teamMemberCapacityActivityAttrTypes})
	} else {
		byName := teamMemberCapacityActivities(c)
		names := make([]string, 0, len(byName))
		for n := range byName {
			names = append(names, n)
		}
		sort.Strings(names)
		elems := make([]attr.Value, 0, len(names))
		for _, n := range names {
			obj, d := types.ObjectValue(teamMemberCapacityActivityAttrTypes, map[string]attr.Value{
				"name":             types.StringValue(n),
				"capacity_per_day": types.Float64Value(byName[n]),
			})
			diags.Append(d...)
			elems = append(elems, obj)
		}
		set, d := types.SetValue(types.ObjectType{AttrTypes: teamMemberCapacityActivityAttrTypes}, elems)
		diags.Append(d...)
		m.Activities = set
	}

	// days_off: reuse the configured text for an instant the configuration holds.
	known := teamMemberCapacityKnownTimestamps(ctx, m.DaysOff)
	ranges := teamMemberCapacityRanges(c)
	if len(ranges) == 0 {
		m.DaysOff = types.SetNull(types.ObjectType{AttrTypes: teamMemberCapacityDayOffAttrTypes})
	} else {
		elems := make([]attr.Value, 0, len(ranges))
		for _, r := range ranges {
			obj, d := types.ObjectValue(teamMemberCapacityDayOffAttrTypes, map[string]attr.Value{
				"start": types.StringValue(teamMemberCapacityTimestamp(known, r.start)),
				"end":   types.StringValue(teamMemberCapacityTimestamp(known, r.end)),
			})
			diags.Append(d...)
			elems = append(elems, obj)
		}
		set, d := types.SetValue(types.ObjectType{AttrTypes: teamMemberCapacityDayOffAttrTypes}, elems)
		diags.Append(d...)
		m.DaysOff = set
	}

	identity := map[string]attr.Value{
		"id":                   types.StringNull(),
		"display_name":         types.StringNull(),
		"descriptor":           types.StringNull(),
		"is_deleted_in_origin": types.BoolNull(),
	}
	if c.TeamMember != nil {
		if c.TeamMember.Id != nil {
			identity["id"] = types.StringValue(*c.TeamMember.Id)
		}
		if c.TeamMember.DisplayName != nil {
			identity["display_name"] = types.StringValue(*c.TeamMember.DisplayName)
		}
		if c.TeamMember.Descriptor != nil {
			identity["descriptor"] = types.StringValue(*c.TeamMember.Descriptor)
		}
		// The service omits the flag for a live identity.
		deleted := false
		if c.TeamMember.IsDeletedInOrigin != nil {
			deleted = *c.TeamMember.IsDeletedInOrigin
		}
		identity["is_deleted_in_origin"] = types.BoolValue(deleted)
	}
	obj, d := types.ObjectValue(teamMemberCapacityIdentityAttrTypes, identity)
	diags.Append(d...)
	m.TeamMember = obj
	return diags
}

// teamMemberCapacityKnownTimestamps maps each instant a days_off set holds to
// the text it was written with.
func teamMemberCapacityKnownTimestamps(ctx context.Context, set types.Set) map[int64]string {
	out := map[int64]string{}
	if set.IsNull() || set.IsUnknown() {
		return out
	}
	var elems []teamMemberCapacityDayOffModel
	if diags := set.ElementsAs(ctx, &elems, false); diags.HasError() {
		return out
	}
	for _, e := range elems {
		for _, s := range []string{e.Start.ValueString(), e.End.ValueString()} {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				out[t.UnixNano()] = s
			}
		}
	}
	return out
}

func teamMemberCapacityTimestamp(known map[int64]string, t time.Time) string {
	if s, ok := known[t.UnixNano()]; ok {
		return s
	}
	return t.UTC().Format(time.RFC3339)
}
