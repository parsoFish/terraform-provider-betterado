package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

// Values the service reports for a project whose release settings were never
// changed. Delete of betterado_release_settings stores them again because a
// project cannot drop the setting.
const (
	releaseSettingsDefaultDeletedReleaseDays = 14
	releaseSettingsDefaultPolicyDays         = 30
	releaseSettingsDefaultPolicyReleases     = 3
	releaseSettingsMaximumPolicyDays         = 365
	releaseSettingsMaximumPolicyReleases     = 25
)

// releaseSettingsModel is the tfsdk model of betterado_release_settings.
type releaseSettingsModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Retention  types.Object `tfsdk:"retention"`
	Compliance types.Object `tfsdk:"compliance"`
}

type releaseSettingsRetentionModel struct {
	DaysToKeepDeletedReleases types.Int64  `tfsdk:"days_to_keep_deleted_releases"`
	DefaultPolicy             types.Object `tfsdk:"default_environment_retention_policy"`
	MaximumPolicy             types.Object `tfsdk:"maximum_environment_retention_policy"`
}

type releaseSettingsPolicyModel struct {
	DaysToKeep     types.Int64 `tfsdk:"days_to_keep"`
	ReleasesToKeep types.Int64 `tfsdk:"releases_to_keep"`
	RetainBuild    types.Bool  `tfsdk:"retain_build"`
}

type releaseSettingsComplianceModel struct {
	CheckForCredentialsAndOtherSecrets types.Bool `tfsdk:"check_for_credentials_and_other_secrets"`
}

var (
	releaseSettingsPolicyAttrTypes = map[string]attr.Type{
		"days_to_keep":     types.Int64Type,
		"releases_to_keep": types.Int64Type,
		"retain_build":     types.BoolType,
	}
	releaseSettingsRetentionAttrTypes = map[string]attr.Type{
		"days_to_keep_deleted_releases":        types.Int64Type,
		"default_environment_retention_policy": types.ObjectType{AttrTypes: releaseSettingsPolicyAttrTypes},
		"maximum_environment_retention_policy": types.ObjectType{AttrTypes: releaseSettingsPolicyAttrTypes},
	}
	releaseSettingsComplianceAttrTypes = map[string]attr.Type{
		"check_for_credentials_and_other_secrets": types.BoolType,
	}
)

// releaseSettingsAsOptions reads a null or unknown object as "nothing set".
var releaseSettingsAsOptions = basetypes.ObjectAsOptions{UnhandledNullAsEmpty: true, UnhandledUnknownAsEmpty: true}

// releaseSettingsDefaults returns the settings of a project that never changed
// them.
func releaseSettingsDefaults() *releaseapi.ReleaseSettings {
	deleted := releaseSettingsDefaultDeletedReleaseDays
	defaultDays, defaultReleases := releaseSettingsDefaultPolicyDays, releaseSettingsDefaultPolicyReleases
	maxDays, maxReleases := releaseSettingsMaximumPolicyDays, releaseSettingsMaximumPolicyReleases
	retain, scan := true, false
	return &releaseapi.ReleaseSettings{
		RetentionSettings: &releaseapi.RetentionSettings{
			DaysToKeepDeletedReleases: &deleted,
			DefaultEnvironmentRetentionPolicy: &releaseapi.EnvironmentRetentionPolicy{
				DaysToKeep: &defaultDays, ReleasesToKeep: &defaultReleases, RetainBuild: &retain,
			},
			MaximumEnvironmentRetentionPolicy: &releaseapi.EnvironmentRetentionPolicy{
				DaysToKeep: &maxDays, ReleasesToKeep: &maxReleases, RetainBuild: &retain,
			},
		},
		ComplianceSettings: &releaseapi.ComplianceSettings{CheckForCredentialsAndOtherSecrets: &scan},
	}
}

func releaseSettingsClonePolicy(in *releaseapi.EnvironmentRetentionPolicy) *releaseapi.EnvironmentRetentionPolicy {
	out := &releaseapi.EnvironmentRetentionPolicy{}
	if in != nil {
		*out = *in
	}
	return out
}

// releaseSettingsApply returns a copy of current with every value the model
// holds (known, non-null) written over it. The service replaces the whole
// document on PUT, so the values the configuration does not set are carried
// over from what is stored. The inputs are not changed.
func releaseSettingsApply(ctx context.Context, current *releaseapi.ReleaseSettings, plan *releaseSettingsModel) (*releaseapi.ReleaseSettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := &releaseapi.ReleaseSettings{RetentionSettings: &releaseapi.RetentionSettings{}, ComplianceSettings: &releaseapi.ComplianceSettings{}}
	if current != nil && current.RetentionSettings != nil {
		*out.RetentionSettings = *current.RetentionSettings
	}
	if current != nil && current.ComplianceSettings != nil {
		*out.ComplianceSettings = *current.ComplianceSettings
	}
	out.RetentionSettings.DefaultEnvironmentRetentionPolicy = releaseSettingsClonePolicy(out.RetentionSettings.DefaultEnvironmentRetentionPolicy)
	out.RetentionSettings.MaximumEnvironmentRetentionPolicy = releaseSettingsClonePolicy(out.RetentionSettings.MaximumEnvironmentRetentionPolicy)

	var retention releaseSettingsRetentionModel
	diags.Append(plan.Retention.As(ctx, &retention, releaseSettingsAsOptions)...)
	var compliance releaseSettingsComplianceModel
	diags.Append(plan.Compliance.As(ctx, &compliance, releaseSettingsAsOptions)...)
	if diags.HasError() {
		return nil, diags
	}

	if v, ok := releaseSettingsKnownInt(retention.DaysToKeepDeletedReleases); ok {
		out.RetentionSettings.DaysToKeepDeletedReleases = &v
	}
	diags.Append(releaseSettingsApplyPolicy(ctx, out.RetentionSettings.DefaultEnvironmentRetentionPolicy, retention.DefaultPolicy)...)
	diags.Append(releaseSettingsApplyPolicy(ctx, out.RetentionSettings.MaximumEnvironmentRetentionPolicy, retention.MaximumPolicy)...)
	if !compliance.CheckForCredentialsAndOtherSecrets.IsNull() && !compliance.CheckForCredentialsAndOtherSecrets.IsUnknown() {
		v := compliance.CheckForCredentialsAndOtherSecrets.ValueBool()
		out.ComplianceSettings.CheckForCredentialsAndOtherSecrets = &v
	}
	if diags.HasError() {
		return nil, diags
	}
	return out, diags
}

func releaseSettingsKnownInt(v types.Int64) (int, bool) {
	if v.IsNull() || v.IsUnknown() {
		return 0, false
	}
	return int(v.ValueInt64()), true
}

// releaseSettingsApplyPolicy writes the known values of obj into policy, which
// the caller owns (it is a copy).
func releaseSettingsApplyPolicy(ctx context.Context, policy *releaseapi.EnvironmentRetentionPolicy, obj types.Object) diag.Diagnostics {
	var m releaseSettingsPolicyModel
	diags := obj.As(ctx, &m, releaseSettingsAsOptions)
	if diags.HasError() {
		return diags
	}
	if v, ok := releaseSettingsKnownInt(m.DaysToKeep); ok {
		policy.DaysToKeep = &v
	}
	if v, ok := releaseSettingsKnownInt(m.ReleasesToKeep); ok {
		policy.ReleasesToKeep = &v
	}
	if !m.RetainBuild.IsNull() && !m.RetainBuild.IsUnknown() {
		v := m.RetainBuild.ValueBool()
		policy.RetainBuild = &v
	}
	return diags
}

func releaseSettingsInt(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func releaseSettingsBool(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

func releaseSettingsFlattenPolicy(p *releaseapi.EnvironmentRetentionPolicy) (types.Object, diag.Diagnostics) {
	if p == nil {
		return types.ObjectNull(releaseSettingsPolicyAttrTypes), nil
	}
	return types.ObjectValue(releaseSettingsPolicyAttrTypes, map[string]attr.Value{
		"days_to_keep":     releaseSettingsInt(p.DaysToKeep),
		"releases_to_keep": releaseSettingsInt(p.ReleasesToKeep),
		"retain_build":     releaseSettingsBool(p.RetainBuild),
	})
}

// releaseSettingsFlatten maps the stored settings to the retention and
// compliance objects. A missing section becomes a null object.
func releaseSettingsFlatten(s *releaseapi.ReleaseSettings) (retention, compliance types.Object, diags diag.Diagnostics) {
	retention = types.ObjectNull(releaseSettingsRetentionAttrTypes)
	compliance = types.ObjectNull(releaseSettingsComplianceAttrTypes)
	if s == nil {
		return retention, compliance, diags
	}
	if r := s.RetentionSettings; r != nil {
		defaultPolicy, d := releaseSettingsFlattenPolicy(r.DefaultEnvironmentRetentionPolicy)
		diags.Append(d...)
		maximumPolicy, d := releaseSettingsFlattenPolicy(r.MaximumEnvironmentRetentionPolicy)
		diags.Append(d...)
		var d2 diag.Diagnostics
		retention, d2 = types.ObjectValue(releaseSettingsRetentionAttrTypes, map[string]attr.Value{
			"days_to_keep_deleted_releases":        releaseSettingsInt(r.DaysToKeepDeletedReleases),
			"default_environment_retention_policy": defaultPolicy,
			"maximum_environment_retention_policy": maximumPolicy,
		})
		diags.Append(d2...)
	}
	if c := s.ComplianceSettings; c != nil {
		var d diag.Diagnostics
		compliance, d = types.ObjectValue(releaseSettingsComplianceAttrTypes, map[string]attr.Value{
			"check_for_credentials_and_other_secrets": releaseSettingsBool(c.CheckForCredentialsAndOtherSecrets),
		})
		diags.Append(d...)
	}
	return retention, compliance, diags
}

// releaseSettingsFromAPI fills the retention and compliance of model from the
// settings the service returned and fails when it returned none.
func releaseSettingsFromAPI(model *releaseSettingsModel, s *releaseapi.ReleaseSettings) diag.Diagnostics {
	if s == nil {
		var diags diag.Diagnostics
		diags.AddError("Release settings missing", fmt.Sprintf("the service returned no release settings for project %q", model.ProjectID.ValueString()))
		return diags
	}
	retention, compliance, diags := releaseSettingsFlatten(s)
	model.Retention = retention
	model.Compliance = compliance
	return diags
}
