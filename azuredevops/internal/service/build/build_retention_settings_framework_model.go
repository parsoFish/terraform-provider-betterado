package build

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// buildRetentionSettingsModel is the state shape shared by the betterado_build_retention_settings
// resource and data source. The four writable values mirror the API's four retention rules; the
// *_min and *_max attributes are the bounds the organisation's policy puts on each of them.
type buildRetentionSettingsModel struct {
	ID                              types.String `tfsdk:"id"`
	ProjectID                       types.String `tfsdk:"project_id"`
	PurgeRuns                       types.Int64  `tfsdk:"purge_runs"`
	PurgeRunsMin                    types.Int64  `tfsdk:"purge_runs_min"`
	PurgeRunsMax                    types.Int64  `tfsdk:"purge_runs_max"`
	PurgeArtifacts                  types.Int64  `tfsdk:"purge_artifacts"`
	PurgeArtifactsMin               types.Int64  `tfsdk:"purge_artifacts_min"`
	PurgeArtifactsMax               types.Int64  `tfsdk:"purge_artifacts_max"`
	PurgePullRequestRuns            types.Int64  `tfsdk:"purge_pull_request_runs"`
	PurgePullRequestRunsMin         types.Int64  `tfsdk:"purge_pull_request_runs_min"`
	PurgePullRequestRunsMax         types.Int64  `tfsdk:"purge_pull_request_runs_max"`
	RetainRunsPerProtectedBranch    types.Int64  `tfsdk:"retain_runs_per_protected_branch"`
	RetainRunsPerProtectedBranchMin types.Int64  `tfsdk:"retain_runs_per_protected_branch_min"`
	RetainRunsPerProtectedBranchMax types.Int64  `tfsdk:"retain_runs_per_protected_branch_max"`
}

// buildRetentionValues is the four writable retention values, nil where a value is not set. It is
// what the resource sends, what it remembers as the prior state, and what a read must show.
type buildRetentionValues struct {
	PurgeRuns                    *int `json:"purge_runs,omitempty"`
	PurgeArtifacts               *int `json:"purge_artifacts,omitempty"`
	PurgePullRequestRuns         *int `json:"purge_pull_request_runs,omitempty"`
	RetainRunsPerProtectedBranch *int `json:"retain_runs_per_protected_branch,omitempty"`
}

// empty reports whether no value is set.
func (v buildRetentionValues) empty() bool {
	return v.PurgeRuns == nil && v.PurgeArtifacts == nil && v.PurgePullRequestRuns == nil && v.RetainRunsPerProtectedBranch == nil
}

// matches reports whether every value set in v equals the one the API reports.
func (v buildRetentionValues) matches(got *build.ProjectRetentionSetting) bool {
	if got == nil {
		return false
	}
	same := func(want *int, rule *build.RetentionSetting) bool {
		if want == nil {
			return true
		}
		return rule != nil && rule.Value != nil && *rule.Value == *want
	}
	return same(v.PurgeRuns, got.PurgeRuns) &&
		same(v.PurgeArtifacts, got.PurgeArtifacts) &&
		same(v.PurgePullRequestRuns, got.PurgePullRequestRuns) &&
		same(v.RetainRunsPerProtectedBranch, got.RetainRunsPerProtectedBranch)
}

// buildRetentionValuesFromAPI reads all four current values from an API response.
func buildRetentionValuesFromAPI(got *build.ProjectRetentionSetting) buildRetentionValues {
	value := func(rule *build.RetentionSetting) *int {
		if rule == nil || rule.Value == nil {
			return nil
		}
		v := *rule.Value
		return &v
	}
	if got == nil {
		return buildRetentionValues{}
	}
	return buildRetentionValues{
		PurgeRuns:                    value(got.PurgeRuns),
		PurgeArtifacts:               value(got.PurgeArtifacts),
		PurgePullRequestRuns:         value(got.PurgePullRequestRuns),
		RetainRunsPerProtectedBranch: value(got.RetainRunsPerProtectedBranch),
	}
}

// buildRetentionValuesFromModel reads the values the model sets (known and non-null).
func buildRetentionValuesFromModel(m buildRetentionSettingsModel) buildRetentionValues {
	pick := func(v types.Int64) *int {
		if v.IsNull() || v.IsUnknown() {
			return nil
		}
		n := int(v.ValueInt64())
		return &n
	}
	return buildRetentionValues{
		PurgeRuns:                    pick(m.PurgeRuns),
		PurgeArtifacts:               pick(m.PurgeArtifacts),
		PurgePullRequestRuns:         pick(m.PurgePullRequestRuns),
		RetainRunsPerProtectedBranch: pick(m.RetainRunsPerProtectedBranch),
	}
}

// updateModel builds the PATCH body, sending only the values that are set.
func (v buildRetentionValues) updateModel() *build.UpdateProjectRetentionSettingModel {
	rule := func(n *int) *build.UpdateRetentionSettingModel {
		if n == nil {
			return nil
		}
		return &build.UpdateRetentionSettingModel{Value: n}
	}
	return &build.UpdateProjectRetentionSettingModel{
		RunRetention:                 rule(v.PurgeRuns),
		ArtifactsRetention:           rule(v.PurgeArtifacts),
		PullRequestRunRetention:      rule(v.PurgePullRequestRuns),
		RetainRunsPerProtectedBranch: rule(v.RetainRunsPerProtectedBranch),
	}
}

// buildRetentionSettingsFlatten sets every value and bound of the model from an API response and
// leaves ID and ProjectID untouched.
func buildRetentionSettingsFlatten(got *build.ProjectRetentionSetting, m *buildRetentionSettingsModel) {
	read := func(rule *build.RetentionSetting) (value, minimum, maximum types.Int64) {
		value, minimum, maximum = types.Int64Null(), types.Int64Null(), types.Int64Null()
		if rule == nil {
			return value, minimum, maximum
		}
		if rule.Value != nil {
			value = types.Int64Value(int64(*rule.Value))
		}
		if rule.Min != nil {
			minimum = types.Int64Value(int64(*rule.Min))
		}
		if rule.Max != nil {
			maximum = types.Int64Value(int64(*rule.Max))
		}
		return value, minimum, maximum
	}
	m.PurgeRuns, m.PurgeRunsMin, m.PurgeRunsMax = read(got.PurgeRuns)
	m.PurgeArtifacts, m.PurgeArtifactsMin, m.PurgeArtifactsMax = read(got.PurgeArtifacts)
	m.PurgePullRequestRuns, m.PurgePullRequestRunsMin, m.PurgePullRequestRunsMax = read(got.PurgePullRequestRuns)
	m.RetainRunsPerProtectedBranch, m.RetainRunsPerProtectedBranchMin, m.RetainRunsPerProtectedBranchMax = read(got.RetainRunsPerProtectedBranch)
}
