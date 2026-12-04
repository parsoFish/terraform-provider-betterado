package build

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// buildSettingsOrganizationID is the ID of the resource that manages the organisation-wide settings
// (no project_id): the API serves the settings with or without a project in the route.
const buildSettingsOrganizationID = "organization"

// buildSettingsModel is the tfsdk model of the betterado_build_settings resource.
type buildSettingsModel struct {
	ID                                   types.String `tfsdk:"id"`
	ProjectID                            types.String `tfsdk:"project_id"`
	DaysToKeepDeletedBuildsBeforeDestroy types.Int64  `tfsdk:"days_to_keep_deleted_builds_before_destroy"`
	DefaultRetentionPolicy               types.Object `tfsdk:"default_retention_policy"`
	MaximumRetentionPolicy               types.Object `tfsdk:"maximum_retention_policy"`
}

// buildSettingsDataSourceModel is the tfsdk model of the betterado_build_settings data source.
type buildSettingsDataSourceModel struct {
	ID                                   types.String `tfsdk:"id"`
	ProjectID                            types.String `tfsdk:"project_id"`
	DaysToKeepDeletedBuildsBeforeDestroy types.Int64  `tfsdk:"days_to_keep_deleted_builds_before_destroy"`
	DefaultRetentionPolicy               types.Object `tfsdk:"default_retention_policy"`
	MaximumRetentionPolicy               types.Object `tfsdk:"maximum_retention_policy"`
}

// buildSettingsPolicyModel is the tfsdk model of one retention policy object.
type buildSettingsPolicyModel struct {
	Branches              types.Set   `tfsdk:"branches"`
	Artifacts             types.Set   `tfsdk:"artifacts"`
	ArtifactTypesToDelete types.Set   `tfsdk:"artifact_types_to_delete"`
	DaysToKeep            types.Int64 `tfsdk:"days_to_keep"`
	MinimumToKeep         types.Int64 `tfsdk:"minimum_to_keep"`
	DeleteBuildRecord     types.Bool  `tfsdk:"delete_build_record"`
	DeleteTestResults     types.Bool  `tfsdk:"delete_test_results"`
}

var buildSettingsPolicyAttrTypes = map[string]attr.Type{
	"branches":                 types.SetType{ElemType: types.StringType},
	"artifacts":                types.SetType{ElemType: types.StringType},
	"artifact_types_to_delete": types.SetType{ElemType: types.StringType},
	"days_to_keep":             types.Int64Type,
	"minimum_to_keep":          types.Int64Type,
	"delete_build_record":      types.BoolType,
	"delete_test_results":      types.BoolType,
}

// buildSettingsProject returns the project of a settings read or write, nil for the organisation.
func buildSettingsProject(projectID types.String) *string {
	if projectID.IsNull() || projectID.IsUnknown() || projectID.ValueString() == "" {
		return nil
	}
	return converter.String(projectID.ValueString())
}

// buildSettingsIDFor returns the resource ID for a project, or the organisation ID.
func buildSettingsIDFor(project *string) string {
	if project == nil {
		return buildSettingsOrganizationID
	}
	return *project
}

// buildSettingsPolicyFlatten maps an API retention policy to its schema object. A policy the API
// did not return is a null object.
func buildSettingsPolicyFlatten(ctx context.Context, policy *build.RetentionPolicy) (types.Object, diag.Diagnostics) {
	null := types.ObjectNull(buildSettingsPolicyAttrTypes)
	if policy == nil {
		return null, nil
	}
	var diags diag.Diagnostics
	strSet := func(values *[]string) types.Set {
		var items []string
		if values != nil {
			items = *values
		}
		set, d := types.SetValueFrom(ctx, types.StringType, items)
		diags.Append(d...)
		return set
	}
	model := buildSettingsPolicyModel{
		Branches:              strSet(policy.Branches),
		Artifacts:             strSet(policy.Artifacts),
		ArtifactTypesToDelete: strSet(policy.ArtifactTypesToDelete),
		DaysToKeep:            buildSettingsInt64(policy.DaysToKeep),
		MinimumToKeep:         buildSettingsInt64(policy.MinimumToKeep),
		DeleteBuildRecord:     types.BoolPointerValue(policy.DeleteBuildRecord),
		DeleteTestResults:     types.BoolPointerValue(policy.DeleteTestResults),
	}
	if diags.HasError() {
		return null, diags
	}
	obj, d := types.ObjectValueFrom(ctx, buildSettingsPolicyAttrTypes, model)
	diags.Append(d...)
	return obj, diags
}

func buildSettingsInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// buildSettingsFlatten maps the API settings onto the model values every attribute shares.
func buildSettingsFlatten(ctx context.Context, settings *build.BuildSettings) (days types.Int64, def, maxi types.Object, diags diag.Diagnostics) {
	days = buildSettingsInt64(settings.DaysToKeepDeletedBuildsBeforeDestroy)
	var d diag.Diagnostics
	def, d = buildSettingsPolicyFlatten(ctx, settings.DefaultRetentionPolicy)
	diags.Append(d...)
	maxi, d = buildSettingsPolicyFlatten(ctx, settings.MaximumRetentionPolicy)
	diags.Append(d...)
	return days, def, maxi, diags
}

// buildSettingsPolicyOverlay returns current with every value the plan sets applied. Values the
// plan leaves null or unknown keep the current setting, so a partial policy never resets the rest.
// The inputs are not modified.
func buildSettingsPolicyOverlay(ctx context.Context, current *build.RetentionPolicy, plan types.Object) (*build.RetentionPolicy, diag.Diagnostics) {
	merged := buildSettingsCopyPolicy(current)
	if plan.IsNull() || plan.IsUnknown() {
		return merged, nil
	}
	var model buildSettingsPolicyModel
	diags := plan.As(ctx, &model, basetypes.ObjectAsOptions{UnhandledNullAsEmpty: true, UnhandledUnknownAsEmpty: true})
	if diags.HasError() {
		return nil, diags
	}
	if merged == nil {
		merged = &build.RetentionPolicy{}
	}
	apply := func(set types.Set, target **[]string) {
		if set.IsNull() || set.IsUnknown() {
			return
		}
		var items []string
		diags.Append(set.ElementsAs(ctx, &items, false)...)
		if items == nil {
			items = []string{}
		}
		*target = &items
	}
	apply(model.Branches, &merged.Branches)
	apply(model.Artifacts, &merged.Artifacts)
	apply(model.ArtifactTypesToDelete, &merged.ArtifactTypesToDelete)
	if !model.DaysToKeep.IsNull() && !model.DaysToKeep.IsUnknown() {
		merged.DaysToKeep = converter.Int(int(model.DaysToKeep.ValueInt64()))
	}
	if !model.MinimumToKeep.IsNull() && !model.MinimumToKeep.IsUnknown() {
		merged.MinimumToKeep = converter.Int(int(model.MinimumToKeep.ValueInt64()))
	}
	if !model.DeleteBuildRecord.IsNull() && !model.DeleteBuildRecord.IsUnknown() {
		merged.DeleteBuildRecord = converter.Bool(model.DeleteBuildRecord.ValueBool())
	}
	if !model.DeleteTestResults.IsNull() && !model.DeleteTestResults.IsUnknown() {
		merged.DeleteTestResults = converter.Bool(model.DeleteTestResults.ValueBool())
	}
	return merged, diags
}

// buildSettingsMerge returns the settings to send: the current settings with every value the plan
// sets applied.
func buildSettingsMerge(ctx context.Context, current *build.BuildSettings, plan buildSettingsModel) (*build.BuildSettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	merged := &build.BuildSettings{DaysToKeepDeletedBuildsBeforeDestroy: current.DaysToKeepDeletedBuildsBeforeDestroy}
	if !plan.DaysToKeepDeletedBuildsBeforeDestroy.IsNull() && !plan.DaysToKeepDeletedBuildsBeforeDestroy.IsUnknown() {
		merged.DaysToKeepDeletedBuildsBeforeDestroy = converter.Int(int(plan.DaysToKeepDeletedBuildsBeforeDestroy.ValueInt64()))
	}
	var d diag.Diagnostics
	merged.DefaultRetentionPolicy, d = buildSettingsPolicyOverlay(ctx, current.DefaultRetentionPolicy, plan.DefaultRetentionPolicy)
	diags.Append(d...)
	merged.MaximumRetentionPolicy, d = buildSettingsPolicyOverlay(ctx, current.MaximumRetentionPolicy, plan.MaximumRetentionPolicy)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	return merged, diags
}

func buildSettingsCopyPolicy(p *build.RetentionPolicy) *build.RetentionPolicy {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Branches = buildSettingsCopyStrings(p.Branches)
	cp.Artifacts = buildSettingsCopyStrings(p.Artifacts)
	cp.ArtifactTypesToDelete = buildSettingsCopyStrings(p.ArtifactTypesToDelete)
	return &cp
}

func buildSettingsCopyStrings(s *[]string) *[]string {
	if s == nil {
		return nil
	}
	cp := append([]string{}, *s...)
	return &cp
}

// buildSettingsCopy returns a deep copy of the settings.
func buildSettingsCopy(s *build.BuildSettings) *build.BuildSettings {
	if s == nil {
		return nil
	}
	return &build.BuildSettings{
		DaysToKeepDeletedBuildsBeforeDestroy: s.DaysToKeepDeletedBuildsBeforeDestroy,
		DefaultRetentionPolicy:               buildSettingsCopyPolicy(s.DefaultRetentionPolicy),
		MaximumRetentionPolicy:               buildSettingsCopyPolicy(s.MaximumRetentionPolicy),
	}
}

// buildSettingsShows reports whether got carries every value want sets. A value want leaves nil is
// not compared, and string lists compare as sets.
func buildSettingsShows(want, got *build.BuildSettings) bool {
	if want == nil {
		return true
	}
	if got == nil {
		return false
	}
	if want.DaysToKeepDeletedBuildsBeforeDestroy != nil &&
		(got.DaysToKeepDeletedBuildsBeforeDestroy == nil || *got.DaysToKeepDeletedBuildsBeforeDestroy != *want.DaysToKeepDeletedBuildsBeforeDestroy) {
		return false
	}
	return buildSettingsPolicyShows(want.DefaultRetentionPolicy, got.DefaultRetentionPolicy) &&
		buildSettingsPolicyShows(want.MaximumRetentionPolicy, got.MaximumRetentionPolicy)
}

func buildSettingsPolicyShows(want, got *build.RetentionPolicy) bool {
	if want == nil {
		return true
	}
	if got == nil {
		return false
	}
	return buildSettingsStringSetShows(want.Branches, got.Branches) &&
		buildSettingsStringSetShows(want.Artifacts, got.Artifacts) &&
		buildSettingsStringSetShows(want.ArtifactTypesToDelete, got.ArtifactTypesToDelete) &&
		buildSettingsIntShows(want.DaysToKeep, got.DaysToKeep) &&
		buildSettingsIntShows(want.MinimumToKeep, got.MinimumToKeep) &&
		buildSettingsBoolShows(want.DeleteBuildRecord, got.DeleteBuildRecord) &&
		buildSettingsBoolShows(want.DeleteTestResults, got.DeleteTestResults)
}

func buildSettingsIntShows(want, got *int) bool { return want == nil || (got != nil && *got == *want) }

func buildSettingsBoolShows(want, got *bool) bool {
	return want == nil || (got != nil && *got == *want)
}

func buildSettingsStringSetShows(want, got *[]string) bool {
	if want == nil {
		return true
	}
	var g []string
	if got != nil {
		g = *got
	}
	return fmt.Sprint(buildSettingsSorted(*want)) == fmt.Sprint(buildSettingsSorted(g))
}

func buildSettingsSorted(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}
