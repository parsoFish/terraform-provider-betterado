package work

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamSettingsUUIDPattern matches the canonical form of a UUID.
var teamSettingsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// The values the service accepts for the bugs behaviour and the working days.
var (
	teamSettingsBugsBehaviors = []string{"off", "asRequirements", "asTasks"}
	teamSettingsWorkingDays   = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
)

// teamSettingsModel is the Terraform model of both betterado_team_settings, the
// resource and the data source: they expose the same attributes.
type teamSettingsModel struct {
	ID                    types.String `tfsdk:"id"`
	ProjectID             types.String `tfsdk:"project_id"`
	TeamID                types.String `tfsdk:"team_id"`
	BacklogIterationID    types.String `tfsdk:"backlog_iteration_id"`
	BacklogVisibilities   types.Map    `tfsdk:"backlog_visibilities"`
	BugsBehavior          types.String `tfsdk:"bugs_behavior"`
	DefaultIterationID    types.String `tfsdk:"default_iteration_id"`
	DefaultIterationMacro types.String `tfsdk:"default_iteration_macro"`
	WorkingDays           types.Set    `tfsdk:"working_days"`
	BacklogIterationPath  types.String `tfsdk:"backlog_iteration_path"`
	BacklogIterationName  types.String `tfsdk:"backlog_iteration_name"`
	DefaultIterationPath  types.String `tfsdk:"default_iteration_path"`
	DefaultIterationName  types.String `tfsdk:"default_iteration_name"`
}

// teamSettingsResourceID is the id of the resource: "<project_id>/<team_id>".
func teamSettingsResourceID(projectID, teamID string) string {
	return projectID + "/" + teamID
}

// teamSettingsParseImportID splits "<project_id>/<team_id>", both UUIDs.
func teamSettingsParseImportID(id string) (projectID, teamID string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || !teamSettingsUUIDPattern.MatchString(parts[0]) || !teamSettingsUUIDPattern.MatchString(parts[1]) {
		return "", "", fmt.Errorf("invalid import id %q: expected <project_id>/<team_id>, both UUIDs", id)
	}
	return parts[0], parts[1], nil
}

// teamSettingsExpandPatch builds the PATCH body from the configuration: only the
// attributes the configuration sets are sent, so a settings resource that sets
// nothing adopts the team's settings without changing them.
func teamSettingsExpandPatch(ctx context.Context, cfg teamSettingsModel) (*work.TeamSettingsPatch, diag.Diagnostics) {
	var diags diag.Diagnostics
	patch := &work.TeamSettingsPatch{}

	if teamSettingsKnown(cfg.BacklogIterationID) {
		id, err := uuid.Parse(cfg.BacklogIterationID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("backlog_iteration_id"), "Invalid backlog_iteration_id", err.Error())
		} else {
			patch.BacklogIteration = &id
		}
	}
	if teamSettingsKnown(cfg.DefaultIterationID) {
		id, err := uuid.Parse(cfg.DefaultIterationID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("default_iteration_id"), "Invalid default_iteration_id", err.Error())
		} else {
			patch.DefaultIteration = &id
		}
	}
	if teamSettingsKnown(cfg.DefaultIterationMacro) {
		patch.DefaultIterationMacro = converter.String(cfg.DefaultIterationMacro.ValueString())
	}
	if teamSettingsKnown(cfg.BugsBehavior) {
		behavior := work.BugsBehavior(cfg.BugsBehavior.ValueString())
		patch.BugsBehavior = &behavior
	}
	if !cfg.BacklogVisibilities.IsNull() && !cfg.BacklogVisibilities.IsUnknown() {
		visibilities := map[string]bool{}
		diags.Append(cfg.BacklogVisibilities.ElementsAs(ctx, &visibilities, false)...)
		patch.BacklogVisibilities = &visibilities
	}
	if !cfg.WorkingDays.IsNull() && !cfg.WorkingDays.IsUnknown() {
		days := []string{}
		diags.Append(cfg.WorkingDays.ElementsAs(ctx, &days, false)...)
		sort.Strings(days)
		patch.WorkingDays = &days
	}
	return patch, diags
}

// teamSettingsPatchIsEmpty reports whether the patch changes nothing.
func teamSettingsPatchIsEmpty(p *work.TeamSettingsPatch) bool {
	return p == nil || (p.BacklogIteration == nil && p.BacklogVisibilities == nil && p.BugsBehavior == nil &&
		p.DefaultIteration == nil && p.DefaultIterationMacro == nil && p.WorkingDays == nil)
}

// teamSettingsRestorePatch builds the PATCH body that puts a team's settings
// back to what they were. The default iteration goes back as its macro when it
// had one, otherwise as the iteration itself: the service refuses both at once.
func teamSettingsRestorePatch(prior *work.TeamSetting) *work.TeamSettingsPatch {
	patch := &work.TeamSettingsPatch{}
	if prior == nil {
		return patch
	}
	// A team that never chose a backlog iteration reports the nil UUID, which the service
	// refuses as a value: that one cannot be put back and is left alone.
	if prior.BacklogIteration != nil && prior.BacklogIteration.Id != nil && *prior.BacklogIteration.Id != uuid.Nil {
		patch.BacklogIteration = prior.BacklogIteration.Id
	}
	if prior.BacklogVisibilities != nil {
		visibilities := make(map[string]bool, len(*prior.BacklogVisibilities))
		for k, v := range *prior.BacklogVisibilities {
			visibilities[k] = v
		}
		patch.BacklogVisibilities = &visibilities
	}
	patch.BugsBehavior = prior.BugsBehavior
	if prior.WorkingDays != nil {
		days := append([]string{}, *prior.WorkingDays...)
		patch.WorkingDays = &days
	}
	switch {
	case prior.DefaultIterationMacro != nil && *prior.DefaultIterationMacro != "":
		patch.DefaultIterationMacro = prior.DefaultIterationMacro
	case prior.DefaultIteration != nil && prior.DefaultIteration.Id != nil:
		patch.DefaultIteration = prior.DefaultIteration.Id
	}
	return patch
}

// teamSettingsDifference compares what the service now returns with what a patch
// asked for and returns the first difference, or "" when the read shows the write.
func teamSettingsDifference(patch *work.TeamSettingsPatch, got *work.TeamSetting) string {
	if got == nil {
		return "the service returned no settings"
	}
	if patch.BacklogIteration != nil && (got.BacklogIteration == nil || got.BacklogIteration.Id == nil || *got.BacklogIteration.Id != *patch.BacklogIteration) {
		return "backlog_iteration_id is not yet " + patch.BacklogIteration.String()
	}
	if patch.DefaultIteration != nil && (got.DefaultIteration == nil || got.DefaultIteration.Id == nil || *got.DefaultIteration.Id != *patch.DefaultIteration) {
		return "default_iteration_id is not yet " + patch.DefaultIteration.String()
	}
	if patch.DefaultIterationMacro != nil && (got.DefaultIterationMacro == nil || *got.DefaultIterationMacro != *patch.DefaultIterationMacro) {
		return "default_iteration_macro is not yet " + *patch.DefaultIterationMacro
	}
	if patch.BugsBehavior != nil && (got.BugsBehavior == nil || *got.BugsBehavior != *patch.BugsBehavior) {
		return "bugs_behavior is not yet " + string(*patch.BugsBehavior)
	}
	if patch.BacklogVisibilities != nil {
		for key, want := range *patch.BacklogVisibilities {
			have, ok := (*teamSettingsVisibilities(got))[key]
			if !ok || have != want {
				return fmt.Sprintf("backlog_visibilities[%q] is not yet %t", key, want)
			}
		}
	}
	if patch.WorkingDays != nil {
		haveDays := []string{}
		if got.WorkingDays != nil {
			haveDays = append(haveDays, *got.WorkingDays...)
		}
		sort.Strings(haveDays)
		wantDays := append([]string{}, *patch.WorkingDays...)
		sort.Strings(wantDays)
		if strings.Join(haveDays, ",") != strings.Join(wantDays, ",") {
			return "working_days are not yet " + strings.Join(wantDays, ",")
		}
	}
	return ""
}

// teamSettingsVisibilities returns the visibilities map of the settings, never nil.
func teamSettingsVisibilities(s *work.TeamSetting) *map[string]bool {
	if s == nil || s.BacklogVisibilities == nil {
		empty := map[string]bool{}
		return &empty
	}
	return s.BacklogVisibilities
}

// teamSettingsFlatten builds the Terraform model from what the service returned.
// managedKeys, when not nil, limits backlog_visibilities to the keys the
// configuration manages (a backlog level the configuration does not name is not
// compared); nil reports every level.
func teamSettingsFlatten(ctx context.Context, projectID, teamID string, s *work.TeamSetting, managedKeys map[string]struct{}) (teamSettingsModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := teamSettingsModel{
		ID:                    types.StringValue(teamSettingsResourceID(projectID, teamID)),
		ProjectID:             types.StringValue(projectID),
		TeamID:                types.StringValue(teamID),
		BacklogIterationID:    types.StringNull(),
		BugsBehavior:          types.StringNull(),
		DefaultIterationID:    types.StringNull(),
		DefaultIterationMacro: types.StringNull(),
		BacklogIterationPath:  types.StringNull(),
		BacklogIterationName:  types.StringNull(),
		DefaultIterationPath:  types.StringNull(),
		DefaultIterationName:  types.StringNull(),
	}
	if s == nil {
		diags.AddError("Empty team settings", "the service returned no settings for the team")
		return m, diags
	}

	if it := s.BacklogIteration; it != nil {
		m.BacklogIterationID = teamSettingsUUIDValue(it.Id)
		m.BacklogIterationPath = teamSettingsStringValue(it.Path)
		m.BacklogIterationName = teamSettingsStringValue(it.Name)
	}
	if it := s.DefaultIteration; it != nil {
		m.DefaultIterationID = teamSettingsUUIDValue(it.Id)
		m.DefaultIterationPath = teamSettingsStringValue(it.Path)
		m.DefaultIterationName = teamSettingsStringValue(it.Name)
	}
	m.DefaultIterationMacro = teamSettingsStringValue(s.DefaultIterationMacro)
	if s.BugsBehavior != nil {
		m.BugsBehavior = types.StringValue(string(*s.BugsBehavior))
	}

	visibilities := make(map[string]bool)
	for key, value := range *teamSettingsVisibilities(s) {
		if _, ok := managedKeys[key]; managedKeys == nil || ok {
			visibilities[key] = value
		}
	}
	var d diag.Diagnostics
	m.BacklogVisibilities, d = types.MapValueFrom(ctx, types.BoolType, visibilities)
	diags.Append(d...)

	days := []string{}
	if s.WorkingDays != nil {
		days = append(days, *s.WorkingDays...)
	}
	sort.Strings(days)
	m.WorkingDays, d = types.SetValueFrom(ctx, types.StringType, days)
	diags.Append(d...)
	return m, diags
}

// teamSettingsManagedKeys returns the backlog visibility keys a prior model
// holds, or nil when it holds none (a fresh import reports every level).
func teamSettingsManagedKeys(prior types.Map) map[string]struct{} {
	if prior.IsNull() || prior.IsUnknown() || len(prior.Elements()) == 0 {
		return nil
	}
	keys := make(map[string]struct{}, len(prior.Elements()))
	for key := range prior.Elements() {
		keys[key] = struct{}{}
	}
	return keys
}

// teamSettingsUUIDValue is the string of an iteration id. A team that never chose a backlog
// iteration reports the nil UUID, which is no iteration: it is null here.
func teamSettingsUUIDValue(id *uuid.UUID) types.String {
	if id == nil || *id == uuid.Nil {
		return types.StringNull()
	}
	return types.StringValue(id.String())
}

func teamSettingsStringValue(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func teamSettingsKnown(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown()
}
