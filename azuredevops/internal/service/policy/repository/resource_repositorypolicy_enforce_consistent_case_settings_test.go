//go:build all || resource_repositorypolicy_enforce_consistent_case

package repository

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// caseEnforceBoolField and caseEnforceIntField reach the model field of a
// settings table entry.
func caseEnforceBoolField(t *testing.T, s caseEnforceSetting, m *enforceConsistentCaseModel) *types.Bool {
	t.Helper()
	f := map[string]*types.Bool{
		"copilot_reviewer_enabled":                 &m.CopilotReviewerEnabled,
		"detect_rename_false_positives_by_default": &m.DetectRenameFalsePositivesByDefault,
		"gvfs_only":                                  &m.GvfsOnly,
		"inherit_pull_request_creation_mode":         &m.InheritPullRequestCreationMode,
		"optimized_by_default":                       &m.OptimizedByDefault,
		"reject_dot_git":                             &m.RejectDotGit,
		"repo_pull_request_as_draft_by_default":      &m.RepoPullRequestAsDraftByDefault,
		"repo_pull_request_auto_complete_by_default": &m.RepoPullRequestAutoCompleteByDefault,
		"revert_enabled":                             &m.RevertEnabled,
		"strict_vote_mode":                           &m.StrictVoteMode,
	}[s.attr]
	if f == nil {
		t.Fatalf("setting %s has no entry in caseEnforceBoolField", s.attr)
	}
	return f
}

func caseEnforceIntField(t *testing.T, s caseEnforceSetting, m *enforceConsistentCaseModel) *types.Int64 {
	t.Helper()
	f := map[string]*types.Int64{
		"allowed_fork_targets":        &m.AllowedForkTargets,
		"breadcrumb_days":             &m.BreadcrumbDays,
		"copilot_review_effort_level": &m.CopilotReviewEffortLevel,
	}[s.attr]
	if f == nil {
		t.Fatalf("setting %s has no entry in caseEnforceIntField", s.attr)
	}
	return f
}

// caseEnforceResourceSettingsAttributes are the resource attributes of the extra settings.
func caseEnforceResourceSettingsAttributes() map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{}
	for _, f := range caseEnforceSettingFields() {
		attrs[f.Attr] = f.Schema
	}
	return attrs
}

// enforceCaseTestAllSettings is what the service returns for a policy with every extra setting set;
// versions come back as objects, ids lowercased.
func enforceCaseTestAllSettings() map[string]interface{} {
	return map[string]interface{}{
		"enforceConsistentCase":                true,
		"scope":                                []interface{}{map[string]interface{}{"repositoryId": nil}},
		"allowedForkTargets":                   float64(3),
		"breadcrumbDays":                       float64(14),
		"copilotReviewEffortLevel":             float64(2),
		"copilotReviewerEnabled":               true,
		"detectRenameFalsePositivesByDefault":  false,
		"gvfsOnly":                             true,
		"inheritPullRequestCreationMode":       false,
		"optimizedByDefault":                   true,
		"rejectDotGit":                         true,
		"repoPullRequestAsDraftByDefault":      true,
		"repoPullRequestAutoCompleteByDefault": false,
		"revertEnabled":                        true,
		"strictVoteMode":                       true,
		"gvfsExemptUsers":                      []interface{}{"5f7d94c9-9bbd-4dd1-9ad7-b203eb2e21d9"},
		"gvfsAllowedVersionRanges": []interface{}{
			map[string]interface{}{
				"min": map[string]interface{}{"major": float64(1), "minor": float64(2), "build": float64(3), "revision": float64(4)},
				"max": nil,
			},
		},
	}
}

// policy-106: a configuration of the Git repository settings type carries more than
// enforceConsistentCase; every key the service returns is read, and written back unchanged.
func TestUnitEnforceConsistentCase_Settings_RoundTrip(t *testing.T) {
	ctx := context.Background()
	project := enforceCaseTestProject
	pc := enforceCaseTestAPI(41, 1, true)
	pc.Settings = enforceCaseTestAllSettings()

	var m enforceConsistentCaseModel
	require.False(t, flattenEnforceConsistentCase(ctx, &m, pc, &project).HasError())

	assert.EqualValues(t, 3, m.AllowedForkTargets.ValueInt64())
	assert.EqualValues(t, 14, m.BreadcrumbDays.ValueInt64())
	assert.EqualValues(t, 2, m.CopilotReviewEffortLevel.ValueInt64())
	assert.True(t, m.CopilotReviewerEnabled.ValueBool())
	assert.False(t, m.DetectRenameFalsePositivesByDefault.IsNull())
	assert.False(t, m.DetectRenameFalsePositivesByDefault.ValueBool(), "an explicit false is false, not null")
	assert.True(t, m.GvfsOnly.ValueBool())
	assert.False(t, m.InheritPullRequestCreationMode.ValueBool())
	assert.True(t, m.OptimizedByDefault.ValueBool())
	assert.True(t, m.RejectDotGit.ValueBool())
	assert.True(t, m.RepoPullRequestAsDraftByDefault.ValueBool())
	assert.False(t, m.RepoPullRequestAutoCompleteByDefault.ValueBool())
	assert.True(t, m.RevertEnabled.ValueBool())
	assert.True(t, m.StrictVoteMode.ValueBool())

	var users []string
	require.False(t, m.GvfsExemptUsers.ElementsAs(ctx, &users, false).HasError())
	assert.Equal(t, []string{"5f7d94c9-9bbd-4dd1-9ad7-b203eb2e21d9"}, users)
	var ranges []caseEnforceVersionRangeModel
	require.False(t, m.GvfsAllowedVersionRanges.ElementsAs(ctx, &ranges, false).HasError())
	require.Len(t, ranges, 1)
	assert.Equal(t, "1.2.3.4", ranges[0].Min.ValueString(), "a version object is rendered as four dot-separated numbers")
	assert.True(t, ranges[0].Max.IsNull(), "an open bound is null")

	// What was read is what a plan holding it sends: no setting is lost or invented.
	written, _, d := expandEnforceConsistentCase(ctx, &m)
	require.False(t, d.HasError(), "%v", d)
	sent := written.Settings.(map[string]interface{})
	assert.Equal(t, int64(3), sent["allowedForkTargets"])
	assert.Equal(t, false, sent["detectRenameFalsePositivesByDefault"])
	assert.Equal(t, true, sent["strictVoteMode"])
	assert.Equal(t, []string{"5f7d94c9-9bbd-4dd1-9ad7-b203eb2e21d9"}, sent["gvfsExemptUsers"])
	assert.Equal(t, []map[string]interface{}{{"min": "1.2.3.4"}}, sent["gvfsAllowedVersionRanges"])
	assert.Len(t, sent, 2+len(caseEnforceBoolSettings)+len(caseEnforceIntSettings)+2)
}

func TestUnitEnforceConsistentCase_Settings_NullKeysAreUnset(t *testing.T) {
	ctx := context.Background()
	project := enforceCaseTestProject
	pc := enforceCaseTestAPI(41, 1, true)
	// The service returns every key, null where unset.
	settings := map[string]interface{}{"enforceConsistentCase": true, "scope": []interface{}{}}
	for _, s := range caseEnforceBoolSettings {
		settings[s.key] = nil
	}
	for _, s := range caseEnforceIntSettings {
		settings[s.key] = nil
	}
	settings["gvfsExemptUsers"] = nil
	settings["gvfsAllowedVersionRanges"] = nil
	pc.Settings = settings

	var m enforceConsistentCaseModel
	require.False(t, flattenEnforceConsistentCase(ctx, &m, pc, &project).HasError())
	for _, s := range caseEnforceBoolSettings {
		assert.True(t, caseEnforceBoolField(t, s, &m).IsNull(), s.attr)
	}
	for _, s := range caseEnforceIntSettings {
		assert.True(t, caseEnforceIntField(t, s, &m).IsNull(), s.attr)
	}
	assert.True(t, m.GvfsExemptUsers.IsNull())
	assert.True(t, m.GvfsAllowedVersionRanges.IsNull())

	// An unset attribute is not sent, so a write never invents a value.
	written, _, d := expandEnforceConsistentCase(ctx, &m)
	require.False(t, d.HasError(), "%v", d)
	assert.Len(t, written.Settings.(map[string]interface{}), 2, "only enforceConsistentCase and scope")

	// Empty lists are a value, distinct from unset.
	settings["gvfsExemptUsers"] = []interface{}{}
	settings["gvfsAllowedVersionRanges"] = []interface{}{}
	require.False(t, flattenEnforceConsistentCase(ctx, &m, pc, &project).HasError())
	assert.False(t, m.GvfsExemptUsers.IsNull())
	assert.Len(t, m.GvfsExemptUsers.Elements(), 0)
	assert.False(t, m.GvfsAllowedVersionRanges.IsNull())
	assert.Len(t, m.GvfsAllowedVersionRanges.Elements(), 0)
}

func TestUnitEnforceConsistentCase_Settings_ReportsUnexpectedTypes(t *testing.T) {
	project := enforceCaseTestProject
	for name, mutate := range map[string]func(map[string]interface{}){
		"bool is a string":   func(s map[string]interface{}) { s["rejectDotGit"] = "yes" },
		"int is fractional":  func(s map[string]interface{}) { s["breadcrumbDays"] = 7.5 },
		"int is a string":    func(s map[string]interface{}) { s["allowedForkTargets"] = "all" },
		"users is a string":  func(s map[string]interface{}) { s["gvfsExemptUsers"] = "x" },
		"user is a number":   func(s map[string]interface{}) { s["gvfsExemptUsers"] = []interface{}{5.0} },
		"ranges is a string": func(s map[string]interface{}) { s["gvfsAllowedVersionRanges"] = "x" },
		"range is a string":  func(s map[string]interface{}) { s["gvfsAllowedVersionRanges"] = []interface{}{"x"} },
		"version misses parts": func(s map[string]interface{}) {
			s["gvfsAllowedVersionRanges"] = []interface{}{map[string]interface{}{"min": map[string]interface{}{"major": 1.0}}}
		},
		"version is a number": func(s map[string]interface{}) {
			s["gvfsAllowedVersionRanges"] = []interface{}{map[string]interface{}{"max": 4.0}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			pc := enforceCaseTestAPI(41, 1, true)
			settings := enforceCaseTestAllSettings()
			mutate(settings)
			pc.Settings = settings
			var m enforceConsistentCaseModel
			assert.True(t, flattenEnforceConsistentCase(context.Background(), &m, pc, &project).HasError())
		})
	}
}

func TestUnitEnforceConsistentCase_Settings_AcceptsAVersionStringFromTheService(t *testing.T) {
	got, err := caseEnforceVersionString("1.2.3.4")
	require.NoError(t, err)
	assert.Equal(t, "1.2.3.4", got.ValueString())
}

func TestUnitEnforceConsistentCase_Settings_Validators(t *testing.T) {
	attrs := caseEnforceResourceSettingsAttributes()

	users, ok := attrs["gvfs_exempt_users"].(schema.ListAttribute)
	require.True(t, ok)
	runList := func(vals ...string) bool {
		elems := make([]types.String, len(vals))
		for i, v := range vals {
			elems[i] = types.StringValue(v)
		}
		list := types.ListValueMust(types.StringType, enforceCaseTestAttrValues(elems))
		for _, v := range users.Validators {
			var resp validator.ListResponse
			v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: list}, &resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, runList("5f7d94c9-9bbd-4dd1-9ad7-b203eb2e21d9", "11111111-1111-1111-1111-111111111111"))
	assert.True(t, runList())
	assert.False(t, runList("5F7D94C9-9BBD-4DD1-9AD7-B203EB2E21D9"), "uppercase would read back lowercased")
	assert.False(t, runList("not-a-guid"))

	ranges, ok := attrs["gvfs_allowed_version_ranges"].(schema.ListNestedAttribute)
	require.True(t, ok)
	for _, bound := range []string{"min", "max"} {
		a, ok := ranges.NestedObject.Attributes[bound].(schema.StringAttribute)
		require.True(t, ok, bound)
		run := func(v string) bool {
			for _, val := range a.Validators {
				var resp validator.StringResponse
				val.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v)}, &resp)
				if resp.Diagnostics.HasError() {
					return false
				}
			}
			return true
		}
		for _, good := range []string{"1.0.0.0", "10.20.30.40", "0.0.0.0"} {
			assert.True(t, run(good), "%s accepts %s", bound, good)
		}
		// The service rejects fewer than four parts; leading zeros would read back changed.
		for _, bad := range []string{"1.0.0", "1.0", "1", "01.0.0.0", "1.0.0.0.0", "a.b.c.d", "", "1.0.0.-1"} {
			assert.False(t, run(bad), "%s rejects %q", bound, bad)
		}
	}
}

func TestUnitEnforceConsistentCase_Settings_SchemaIsOptionalOnly(t *testing.T) {
	attrs := enforceCaseTestSchema(t).Attributes
	for _, s := range caseEnforceBoolSettings {
		a := attrs[s.attr]
		require.NotNil(t, a, s.attr)
		assert.True(t, a.IsOptional() && !a.IsComputed(), s.attr)
	}
	for _, s := range caseEnforceIntSettings {
		a := attrs[s.attr]
		require.NotNil(t, a, s.attr)
		assert.True(t, a.IsOptional() && !a.IsComputed(), s.attr)
	}
	for _, name := range []string{"gvfs_exempt_users", "gvfs_allowed_version_ranges"} {
		a := attrs[name]
		require.NotNil(t, a, name)
		assert.True(t, a.IsOptional() && !a.IsComputed(), name)
	}
}

func enforceCaseTestAttrValues(in []types.String) []attr.Value {
	out := make([]attr.Value, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

func TestUnitEnforceConsistentCaseDataSource_DecodesTheExtraSettings(t *testing.T) {
	ds, mock, sresp := enforceCaseTestDataSource(t)
	pc := enforceCaseTestAPI(41, 5, true)
	pc.Settings = enforceCaseTestAllSettings()
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, nil)
	resp := enforceCaseTestDataRead(t, ds, sresp, "41")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got enforceConsistentCaseModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.RejectDotGit.ValueBool())
	assert.EqualValues(t, 14, got.BreadcrumbDays.ValueInt64())
	assert.Len(t, got.GvfsAllowedVersionRanges.Elements(), 1)
	assert.Len(t, got.GvfsExemptUsers.Elements(), 1)

	// Every attribute the resource has, the data source has too.
	for name := range enforceCaseTestSchema(t).Attributes {
		assert.Contains(t, sresp.Schema.Attributes, name)
	}
}

func TestUnitEnforceConsistentCase_Settings_ReportsEveryBadSettingInOnePass(t *testing.T) {
	project := enforceCaseTestProject
	pc := enforceCaseTestAPI(41, 1, true)
	settings := enforceCaseTestAllSettings()
	settings["rejectDotGit"] = "yes"
	settings["breadcrumbDays"] = 7.5
	settings["gvfsExemptUsers"] = []interface{}{5.0}
	settings["gvfsAllowedVersionRanges"] = []interface{}{"x"}
	pc.Settings = settings
	var m enforceConsistentCaseModel
	diags := flattenEnforceConsistentCase(context.Background(), &m, pc, &project)
	assert.GreaterOrEqual(t, diags.ErrorsCount(), 4, "%v", diags)
}
