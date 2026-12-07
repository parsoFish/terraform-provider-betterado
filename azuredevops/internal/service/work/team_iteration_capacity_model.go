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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

// teamIterationCapacityModel is the state model shared by the
// betterado_team_iteration_capacity resource and data source.
type teamIterationCapacityModel struct {
	ID                  types.String  `tfsdk:"id"`
	ProjectID           types.String  `tfsdk:"project_id"`
	TeamID              types.String  `tfsdk:"team_id"`
	IterationID         types.String  `tfsdk:"iteration_id"`
	TeamMembers         types.Set     `tfsdk:"team_members"`
	TotalCapacityPerDay types.Float64 `tfsdk:"total_capacity_per_day"`
	TotalDaysOff        types.Int64   `tfsdk:"total_days_off"`
}

// teamIterationCapacityMemberModel is one element of `team_members`.
type teamIterationCapacityMemberModel struct {
	TeamMemberID types.String `tfsdk:"team_member_id"`
	Activities   types.Set    `tfsdk:"activities"`
	DaysOff      types.Set    `tfsdk:"days_off"`
}

// teamIterationCapacityActivityModel is one element of `activities`.
type teamIterationCapacityActivityModel struct {
	Name           types.String  `tfsdk:"name"`
	CapacityPerDay types.Float64 `tfsdk:"capacity_per_day"`
}

// teamIterationCapacityDayOffModel is one element of `days_off`.
type teamIterationCapacityDayOffModel struct {
	Start types.String `tfsdk:"start"`
	End   types.String `tfsdk:"end"`
}

var (
	teamIterationCapacityActivityAttrTypes = map[string]attr.Type{
		"name":             types.StringType,
		"capacity_per_day": types.Float64Type,
	}
	teamIterationCapacityDayOffAttrTypes = map[string]attr.Type{
		"start": types.StringType,
		"end":   types.StringType,
	}
	// teamIterationCapacityMemberAttrTypes is the element type of the resource's `team_members`.
	teamIterationCapacityMemberAttrTypes = map[string]attr.Type{
		"team_member_id": types.StringType,
		"activities":     types.SetType{ElemType: types.ObjectType{AttrTypes: teamIterationCapacityActivityAttrTypes}},
		"days_off":       types.SetType{ElemType: types.ObjectType{AttrTypes: teamIterationCapacityDayOffAttrTypes}},
	}
	// teamIterationCapacityDataMemberAttrTypes is the element type of the data source's `team_members`.
	teamIterationCapacityDataMemberAttrTypes = map[string]attr.Type{
		"team_member_id": types.StringType,
		"display_name":   types.StringType,
		"descriptor":     types.StringType,
		"activities":     types.SetType{ElemType: types.ObjectType{AttrTypes: teamIterationCapacityActivityAttrTypes}},
		"days_off":       types.SetType{ElemType: types.ObjectType{AttrTypes: teamIterationCapacityDayOffAttrTypes}},
	}
)

// teamIterationCapacityID is the resource id and the import id.
func teamIterationCapacityID(projectID, teamID, iterationID string) string {
	return strings.Join([]string{projectID, teamID, iterationID}, "/")
}

// teamIterationCapacityParseUUID parses a UUID argument of the capacity routes.
func teamIterationCapacityParseUUID(name, value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%s %q is not a valid UUID: %w", name, value, err)
	}
	return id, nil
}

// teamIterationCapacityKey is the route of the capacities of one iteration of a team.
type teamIterationCapacityKey struct {
	project   string
	team      string
	iteration uuid.UUID
}

// teamIterationCapacityKeyOf builds the route of a model, validating the iteration id.
func teamIterationCapacityKeyOf(m *teamIterationCapacityModel) (teamIterationCapacityKey, error) {
	iteration, err := teamIterationCapacityParseUUID("iteration_id", m.IterationID.ValueString())
	if err != nil {
		return teamIterationCapacityKey{}, err
	}
	return teamIterationCapacityKey{
		project:   m.ProjectID.ValueString(),
		team:      m.TeamID.ValueString(),
		iteration: iteration,
	}, nil
}

func (k teamIterationCapacityKey) getArgs() azwork.GetCapacitiesWithIdentityRefAndTotalsArgs {
	return azwork.GetCapacitiesWithIdentityRefAndTotalsArgs{
		Project:     &k.project,
		Team:        &k.team,
		IterationId: &k.iteration,
	}
}

func (k teamIterationCapacityKey) replaceArgs(capacities []azwork.TeamMemberCapacityIdentityRef) azwork.ReplaceCapacitiesWithIdentityRefArgs {
	return azwork.ReplaceCapacitiesWithIdentityRefArgs{
		Capacities:  &capacities,
		Project:     &k.project,
		Team:        &k.team,
		IterationId: &k.iteration,
	}
}

// teamIterationCapacityNoActivities is how the service spells "no activities": a
// single activity with no name and no hours. It rejects an empty list.
func teamIterationCapacityNoActivities() []azwork.Activity {
	perDay := float32(0)
	return []azwork.Activity{{CapacityPerDay: &perDay}}
}

// teamIterationCapacityMemberID normalises a member id for comparison.
func teamIterationCapacityMemberID(id string) string {
	return strings.ToLower(strings.TrimSpace(id))
}

// teamIterationCapacityExpand builds the capacities a model writes. A member
// without activities is sent the one nameless zero-hour activity the service
// itself reports for a member with no activities.
func teamIterationCapacityExpand(ctx context.Context, m *teamIterationCapacityModel) ([]azwork.TeamMemberCapacityIdentityRef, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := []azwork.TeamMemberCapacityIdentityRef{}
	if m.TeamMembers.IsNull() || m.TeamMembers.IsUnknown() {
		return out, diags
	}
	var members []teamIterationCapacityMemberModel
	diags.Append(m.TeamMembers.ElementsAs(ctx, &members, false)...)
	if diags.HasError() {
		return nil, diags
	}
	for _, member := range members {
		id := member.TeamMemberID.ValueString()
		if _, err := teamIterationCapacityParseUUID("team_member_id", id); err != nil {
			diags.AddError("Invalid team_members", err.Error())
			continue
		}
		activities := []azwork.Activity{}
		if !member.Activities.IsNull() && !member.Activities.IsUnknown() {
			var elems []teamIterationCapacityActivityModel
			diags.Append(member.Activities.ElementsAs(ctx, &elems, false)...)
			for _, e := range elems {
				name := e.Name.ValueString()
				perDay := float32(e.CapacityPerDay.ValueFloat64())
				activities = append(activities, azwork.Activity{Name: &name, CapacityPerDay: &perDay})
			}
		}
		if len(activities) == 0 {
			activities = teamIterationCapacityNoActivities()
		}
		daysOff := []azwork.DateRange{}
		if !member.DaysOff.IsNull() && !member.DaysOff.IsUnknown() {
			var elems []teamIterationCapacityDayOffModel
			diags.Append(member.DaysOff.ElementsAs(ctx, &elems, false)...)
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
		out = append(out, azwork.TeamMemberCapacityIdentityRef{
			TeamMember: &webapi.IdentityRef{Id: &id},
			Activities: &activities,
			DaysOff:    &daysOff,
		})
	}
	if diags.HasError() {
		return nil, diags
	}
	return out, diags
}

// teamIterationCapacityResetAll builds the write that resets every member the
// service lists to no activities and no days off.
func teamIterationCapacityResetAll(current *azwork.TeamCapacity) []azwork.TeamMemberCapacityIdentityRef {
	out := []azwork.TeamMemberCapacityIdentityRef{}
	if current == nil || current.TeamMembers == nil {
		return out
	}
	for _, m := range *current.TeamMembers {
		if m.TeamMember == nil || m.TeamMember.Id == nil {
			continue
		}
		id := *m.TeamMember.Id
		activities := teamIterationCapacityNoActivities()
		daysOff := []azwork.DateRange{}
		out = append(out, azwork.TeamMemberCapacityIdentityRef{
			TeamMember: &webapi.IdentityRef{Id: &id},
			Activities: &activities,
			DaysOff:    &daysOff,
		})
	}
	return out
}

// teamIterationCapacityFloat converts the API's float32 to the nearest decimal
// float64, so 7.5 and 6.4 read back exactly as configured.
func teamIterationCapacityFloat(v float32) float64 {
	f, err := strconv.ParseFloat(strconv.FormatFloat(float64(v), 'g', -1, 32), 64)
	if err != nil {
		return float64(v)
	}
	return f
}

// teamIterationCapacityRange is a day off as instants, for comparison.
type teamIterationCapacityRange struct{ start, end time.Time }

func teamIterationCapacityRangeLess(r []teamIterationCapacityRange) func(i, j int) bool {
	return func(i, j int) bool {
		if !r[i].start.Equal(r[j].start) {
			return r[i].start.Before(r[j].start)
		}
		return r[i].end.Before(r[j].end)
	}
}

// teamIterationCapacityMemberValues is one member's capacity as comparable values.
type teamIterationCapacityMemberValues struct {
	activities map[string]float64
	daysOff    []teamIterationCapacityRange
}

// empty reports whether the member holds no capacity at all.
func (v teamIterationCapacityMemberValues) empty() bool {
	return len(v.activities) == 0 && len(v.daysOff) == 0
}

func teamIterationCapacityValuesOf(c azwork.TeamMemberCapacityIdentityRef) teamIterationCapacityMemberValues {
	v := teamIterationCapacityMemberValues{activities: map[string]float64{}}
	if c.Activities != nil {
		for _, a := range *c.Activities {
			if a.Name == nil || *a.Name == "" {
				continue
			}
			var perDay float64
			if a.CapacityPerDay != nil {
				perDay = teamIterationCapacityFloat(*a.CapacityPerDay)
			}
			v.activities[*a.Name] = perDay
		}
	}
	if c.DaysOff != nil {
		for _, d := range *c.DaysOff {
			if d.Start == nil || d.End == nil {
				continue
			}
			v.daysOff = append(v.daysOff, teamIterationCapacityRange{start: d.Start.Time.UTC(), end: d.End.Time.UTC()})
		}
	}
	sort.Slice(v.daysOff, teamIterationCapacityRangeLess(v.daysOff))
	return v
}

func (v teamIterationCapacityMemberValues) equal(o teamIterationCapacityMemberValues) bool {
	if len(v.activities) != len(o.activities) || len(v.daysOff) != len(o.daysOff) {
		return false
	}
	for name, perDay := range v.activities {
		if got, ok := o.activities[name]; !ok || got != perDay {
			return false
		}
	}
	for i := range v.daysOff {
		if !v.daysOff[i].start.Equal(o.daysOff[i].start) || !v.daysOff[i].end.Equal(o.daysOff[i].end) {
			return false
		}
	}
	return true
}

// teamIterationCapacityMembersByID indexes capacities by member id. A member
// the service lists twice keeps the last entry.
func teamIterationCapacityMembersByID(capacities []azwork.TeamMemberCapacityIdentityRef) map[string]teamIterationCapacityMemberValues {
	out := map[string]teamIterationCapacityMemberValues{}
	for _, c := range capacities {
		if c.TeamMember == nil || c.TeamMember.Id == nil {
			continue
		}
		out[teamIterationCapacityMemberID(*c.TeamMember.Id)] = teamIterationCapacityValuesOf(c)
	}
	return out
}

// teamIterationCapacitySatisfied reports whether the capacities read show what
// a replace wrote: every written member holds the written values and no other
// member holds any capacity.
func teamIterationCapacitySatisfied(want []azwork.TeamMemberCapacityIdentityRef, got *azwork.TeamCapacity) bool {
	if got == nil || got.TeamMembers == nil {
		return false
	}
	wanted := teamIterationCapacityMembersByID(want)
	have := teamIterationCapacityMembersByID(*got.TeamMembers)
	for id, w := range wanted {
		h, ok := have[id]
		if !ok || !w.equal(h) {
			return false
		}
	}
	for id, h := range have {
		if _, ok := wanted[id]; !ok && !h.empty() {
			return false
		}
	}
	return true
}

// teamIterationCapacityFlatten writes the capacities read from the service into
// the model. The resource keeps a member the model already lists even when it
// holds no capacity (the service lists every team member); a member the model
// does not list is kept only when it holds capacity. The data source (all=true)
// keeps every member. Date strings the model already holds for the same instant
// are kept as written, so a service that reformats a timestamp shows no diff.
func teamIterationCapacityFlatten(ctx context.Context, c *azwork.TeamCapacity, m *teamIterationCapacityModel, all bool) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(teamIterationCapacityID(m.ProjectID.ValueString(), m.TeamID.ValueString(), m.IterationID.ValueString()))

	listed, known := teamIterationCapacityListed(ctx, m.TeamMembers)
	memberTypes := teamIterationCapacityMemberAttrTypes
	if all {
		memberTypes = teamIterationCapacityDataMemberAttrTypes
	}

	type entry struct {
		id   string
		cap  azwork.TeamMemberCapacityIdentityRef
		vals teamIterationCapacityMemberValues
	}
	entries := []entry{}
	if c != nil && c.TeamMembers != nil {
		for _, cp := range *c.TeamMembers {
			if cp.TeamMember == nil || cp.TeamMember.Id == nil {
				continue
			}
			id := teamIterationCapacityMemberID(*cp.TeamMember.Id)
			vals := teamIterationCapacityValuesOf(cp)
			if !all && vals.empty() && !listed[id] {
				continue
			}
			entries = append(entries, entry{id: id, cap: cp, vals: vals})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].id < entries[j].id })

	elems := make([]attr.Value, 0, len(entries))
	for _, e := range entries {
		activities, d := teamIterationCapacityActivitiesSet(e.vals)
		diags.Append(d...)
		daysOff, d := teamIterationCapacityDaysOffSet(e.vals, known)
		diags.Append(d...)
		values := map[string]attr.Value{
			"team_member_id": types.StringValue(*e.cap.TeamMember.Id),
			"activities":     activities,
			"days_off":       daysOff,
		}
		if all {
			values["display_name"] = types.StringPointerValue(e.cap.TeamMember.DisplayName)
			values["descriptor"] = types.StringPointerValue(e.cap.TeamMember.Descriptor)
		} else if listed[e.id] {
			// Keep the id text the configuration wrote (case).
			values["team_member_id"] = types.StringValue(teamIterationCapacityListedText(ctx, m.TeamMembers, e.id, *e.cap.TeamMember.Id))
		}
		obj, d := types.ObjectValue(memberTypes, values)
		diags.Append(d...)
		elems = append(elems, obj)
	}
	set, d := types.SetValue(types.ObjectType{AttrTypes: memberTypes}, elems)
	diags.Append(d...)
	m.TeamMembers = set

	m.TotalCapacityPerDay = types.Float64Value(0)
	m.TotalDaysOff = types.Int64Value(0)
	if c != nil {
		if c.TotalCapacityPerDay != nil {
			m.TotalCapacityPerDay = types.Float64Value(*c.TotalCapacityPerDay)
		}
		if c.TotalDaysOff != nil {
			m.TotalDaysOff = types.Int64Value(int64(*c.TotalDaysOff))
		}
	}
	return diags
}

func teamIterationCapacityActivitiesSet(v teamIterationCapacityMemberValues) (types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: teamIterationCapacityActivityAttrTypes}
	if len(v.activities) == 0 {
		return types.SetNull(elemType), diags
	}
	names := make([]string, 0, len(v.activities))
	for n := range v.activities {
		names = append(names, n)
	}
	sort.Strings(names)
	elems := make([]attr.Value, 0, len(names))
	for _, n := range names {
		obj, d := types.ObjectValue(teamIterationCapacityActivityAttrTypes, map[string]attr.Value{
			"name":             types.StringValue(n),
			"capacity_per_day": types.Float64Value(v.activities[n]),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	set, d := types.SetValue(elemType, elems)
	diags.Append(d...)
	return set, diags
}

func teamIterationCapacityDaysOffSet(v teamIterationCapacityMemberValues, known map[int64]string) (types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: teamIterationCapacityDayOffAttrTypes}
	if len(v.daysOff) == 0 {
		return types.SetNull(elemType), diags
	}
	elems := make([]attr.Value, 0, len(v.daysOff))
	for _, r := range v.daysOff {
		obj, d := types.ObjectValue(teamIterationCapacityDayOffAttrTypes, map[string]attr.Value{
			"start": types.StringValue(teamIterationCapacityTimestamp(known, r.start)),
			"end":   types.StringValue(teamIterationCapacityTimestamp(known, r.end)),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	set, d := types.SetValue(elemType, elems)
	diags.Append(d...)
	return set, diags
}

// teamIterationCapacityListed returns the member ids a team_members set lists
// and the text each instant in their days_off was written with.
func teamIterationCapacityListed(ctx context.Context, set types.Set) (map[string]bool, map[int64]string) {
	ids := map[string]bool{}
	known := map[int64]string{}
	if set.IsNull() || set.IsUnknown() {
		return ids, known
	}
	var members []teamIterationCapacityMemberModel
	if diags := set.ElementsAs(ctx, &members, false); diags.HasError() {
		return ids, known
	}
	for _, member := range members {
		ids[teamIterationCapacityMemberID(member.TeamMemberID.ValueString())] = true
		if member.DaysOff.IsNull() || member.DaysOff.IsUnknown() {
			continue
		}
		var elems []teamIterationCapacityDayOffModel
		if diags := member.DaysOff.ElementsAs(ctx, &elems, false); diags.HasError() {
			continue
		}
		for _, e := range elems {
			for _, s := range []string{e.Start.ValueString(), e.End.ValueString()} {
				if t, err := time.Parse(time.RFC3339, s); err == nil {
					known[t.UnixNano()] = s
				}
			}
		}
	}
	return ids, known
}

// teamIterationCapacityListedText returns the member id text the model wrote
// for the member id, or fallback.
func teamIterationCapacityListedText(ctx context.Context, set types.Set, id, fallback string) string {
	var members []teamIterationCapacityMemberModel
	if diags := set.ElementsAs(ctx, &members, false); diags.HasError() {
		return fallback
	}
	for _, member := range members {
		if teamIterationCapacityMemberID(member.TeamMemberID.ValueString()) == id {
			return member.TeamMemberID.ValueString()
		}
	}
	return fallback
}

func teamIterationCapacityTimestamp(known map[int64]string, t time.Time) string {
	if s, ok := known[t.UnixNano()]; ok {
		return s
	}
	return t.UTC().Format(time.RFC3339)
}
