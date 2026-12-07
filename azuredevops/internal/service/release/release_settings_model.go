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

// releaseSettingsDefaultRetainBuild is the value of the default retention
// policy's retain_build the service starts every project with. Delete stores
// it again.
const releaseSettingsDefaultRetainBuild = true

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

func releaseSettingsClonePolicy(in *releaseapi.EnvironmentRetentionPolicy) *releaseapi.EnvironmentRetentionPolicy {
	out := &releaseapi.EnvironmentRetentionPolicy{}
	if in != nil {
		*out = *in
	}
	return out
}

// releaseSettingsApply returns a copy of current with the one setting the
// service lets a project change, retain_build of the default retention policy,
// written over it when the model holds a value. The service answers every other
// difference with VS402980 and requires the whole document on PUT, so the rest
// is carried over from what is stored. The inputs are not changed.
func releaseSettingsApply(ctx context.Context, current *releaseapi.ReleaseSettings, plan *releaseSettingsModel) (*releaseapi.ReleaseSettings, diag.Diagnostics) {
	out := &releaseapi.ReleaseSettings{RetentionSettings: &releaseapi.RetentionSettings{}, ComplianceSettings: &releaseapi.ComplianceSettings{}}
	if current != nil && current.RetentionSettings != nil {
		*out.RetentionSettings = *current.RetentionSettings
	}
	if current != nil && current.ComplianceSettings != nil {
		*out.ComplianceSettings = *current.ComplianceSettings
	}
	out.RetentionSettings.DefaultEnvironmentRetentionPolicy = releaseSettingsClonePolicy(out.RetentionSettings.DefaultEnvironmentRetentionPolicy)

	var retention releaseSettingsRetentionModel
	diags := plan.Retention.As(ctx, &retention, releaseSettingsAsOptions)
	if diags.HasError() {
		return nil, diags
	}
	var policy releaseSettingsPolicyModel
	diags.Append(retention.DefaultPolicy.As(ctx, &policy, releaseSettingsAsOptions)...)
	if diags.HasError() {
		return nil, diags
	}
	if !policy.RetainBuild.IsNull() && !policy.RetainBuild.IsUnknown() {
		v := policy.RetainBuild.ValueBool()
		out.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild = &v
	}
	return out, diags
}

// releaseSettingsRetentionWithRetainBuild is a retention object holding only the
// retain_build of the default policy.
func releaseSettingsRetentionWithRetainBuild(retain bool) types.Object {
	policy := types.ObjectValueMust(releaseSettingsPolicyAttrTypes, map[string]attr.Value{
		"days_to_keep":     types.Int64Unknown(),
		"releases_to_keep": types.Int64Unknown(),
		"retain_build":     types.BoolValue(retain),
	})
	return types.ObjectValueMust(releaseSettingsRetentionAttrTypes, map[string]attr.Value{
		"days_to_keep_deleted_releases":        types.Int64Unknown(),
		"default_environment_retention_policy": policy,
		"maximum_environment_retention_policy": types.ObjectUnknown(releaseSettingsPolicyAttrTypes),
	})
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
