package repository

import (
	"context"
	"fmt"
	"math"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The "Git repository settings" policy type (7ed39669-...) is a typed settings
// bag, not a single flag: besides enforceConsistentCase and scope the service
// stores the keys below. All of them are null until set; a key a write omits is
// returned as null, so each attribute is Optional only and null means "unset".

const (
	caseEnforceGuidPattern    = `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`
	caseEnforceVersionPattern = `^(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8})){3}$`
)

var (
	caseEnforceGuidRegexp    = regexp.MustCompile(caseEnforceGuidPattern)
	caseEnforceVersionRegexp = regexp.MustCompile(caseEnforceVersionPattern)
)

// caseEnforceBoolSetting maps one boolean settings key to its attribute.
type caseEnforceBoolSetting struct {
	attr  string
	key   string
	desc  string
	field func(*enforceConsistentCaseModel) *types.Bool
}

var caseEnforceBoolSettings = []caseEnforceBoolSetting{
	{
		"copilot_reviewer_enabled", "copilotReviewerEnabled", "Whether the Copilot reviewer is enabled for pull requests.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.CopilotReviewerEnabled },
	},
	{
		"detect_rename_false_positives_by_default", "detectRenameFalsePositivesByDefault", "Whether rename detection filters out false positives by default.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.DetectRenameFalsePositivesByDefault },
	},
	{
		"gvfs_only", "gvfsOnly", "Whether only GVFS (Git Virtual File System) clients may use the repositories.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.GvfsOnly },
	},
	{
		"inherit_pull_request_creation_mode", "inheritPullRequestCreationMode", "Whether repositories inherit the pull request creation mode of the project.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.InheritPullRequestCreationMode },
	},
	{
		"optimized_by_default", "optimizedByDefault", "Whether new repositories are optimized by default.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.OptimizedByDefault },
	},
	{
		"reject_dot_git", "rejectDotGit", "Whether a push that adds a .git folder is rejected.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.RejectDotGit },
	},
	{
		"repo_pull_request_as_draft_by_default", "repoPullRequestAsDraftByDefault", "Whether pull requests are created as drafts by default.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.RepoPullRequestAsDraftByDefault },
	},
	{
		"repo_pull_request_auto_complete_by_default", "repoPullRequestAutoCompleteByDefault", "Whether pull requests are set to auto-complete by default.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.RepoPullRequestAutoCompleteByDefault },
	},
	{
		"revert_enabled", "revertEnabled", "Whether reverting a pull request is enabled.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.RevertEnabled },
	},
	{
		"strict_vote_mode", "strictVoteMode", "Whether strict vote mode is on.",
		func(m *enforceConsistentCaseModel) *types.Bool { return &m.StrictVoteMode },
	},
}

// caseEnforceIntSetting maps one integer settings key to its attribute.
type caseEnforceIntSetting struct {
	attr  string
	key   string
	desc  string
	field func(*enforceConsistentCaseModel) *types.Int64
}

var caseEnforceIntSettings = []caseEnforceIntSetting{
	{
		"allowed_fork_targets", "allowedForkTargets", "The service's numeric AllowedForkTargets value, which limits where repositories may be forked. The service does not publish the members of this enumeration.",
		func(m *enforceConsistentCaseModel) *types.Int64 { return &m.AllowedForkTargets },
	},
	{
		"breadcrumb_days", "breadcrumbDays", "The number of days a breadcrumb is kept.",
		func(m *enforceConsistentCaseModel) *types.Int64 { return &m.BreadcrumbDays },
	},
	{
		"copilot_review_effort_level", "copilotReviewEffortLevel", "The service's numeric CopilotReviewEffortLevel value. The service does not publish the members of this enumeration.",
		func(m *enforceConsistentCaseModel) *types.Int64 { return &m.CopilotReviewEffortLevel },
	},
}

const (
	caseEnforceExemptUsersDesc  = "Identity IDs (lowercase GUIDs) exempt from the GVFS-only restriction."
	caseEnforceVersionRangeDesc = "The GVFS client version ranges that are allowed. A bound is a four-part version such as 1.2.3.4; a range with no bound on one side is open on that side."
)

// caseEnforceVersionRangeModel is one element of gvfs_allowed_version_ranges.
type caseEnforceVersionRangeModel struct {
	Min types.String `tfsdk:"min"`
	Max types.String `tfsdk:"max"`
}

var caseEnforceVersionRangeType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"min": types.StringType,
	"max": types.StringType,
}}

// caseEnforceResourceSettingsAttributes returns the resource's Optional attributes for the extra settings.
func caseEnforceResourceSettingsAttributes() map[string]rschema.Attribute {
	attrs := map[string]rschema.Attribute{}
	for _, s := range caseEnforceBoolSettings {
		attrs[s.attr] = rschema.BoolAttribute{Optional: true, Description: s.desc}
	}
	for _, s := range caseEnforceIntSettings {
		attrs[s.attr] = rschema.Int64Attribute{Optional: true, Description: s.desc}
	}
	attrs["gvfs_exempt_users"] = rschema.ListAttribute{
		ElementType: types.StringType,
		Optional:    true,
		Description: caseEnforceExemptUsersDesc,
		Validators: []validator.List{
			listvalidator.ValueStringsAre(stringvalidator.RegexMatches(caseEnforceGuidRegexp, "must be a lowercase GUID, for example 5f7d94c9-9bbd-4dd1-9ad7-b203eb2e21d9")),
		},
	}
	versionBound := func(which string) rschema.StringAttribute {
		return rschema.StringAttribute{
			Optional:    true,
			Description: "The " + which + " version of the range, as four dot-separated numbers.",
			Validators: []validator.String{
				stringvalidator.RegexMatches(caseEnforceVersionRegexp, "must be a four-part version without leading zeros, for example 1.2.3.4"),
			},
		}
	}
	attrs["gvfs_allowed_version_ranges"] = rschema.ListNestedAttribute{
		Optional:    true,
		Description: caseEnforceVersionRangeDesc,
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"min": versionBound("lowest"),
				"max": versionBound("highest"),
			},
		},
	}
	return attrs
}

// caseEnforceDataSettingsAttributes returns the data source's Computed attributes for the extra settings.
func caseEnforceDataSettingsAttributes() map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{}
	for _, s := range caseEnforceBoolSettings {
		attrs[s.attr] = schema.BoolAttribute{Computed: true, Description: s.desc}
	}
	for _, s := range caseEnforceIntSettings {
		attrs[s.attr] = schema.Int64Attribute{Computed: true, Description: s.desc}
	}
	attrs["gvfs_exempt_users"] = schema.ListAttribute{
		ElementType: types.StringType,
		Computed:    true,
		Description: caseEnforceExemptUsersDesc,
	}
	attrs["gvfs_allowed_version_ranges"] = schema.ListNestedAttribute{
		Computed:    true,
		Description: caseEnforceVersionRangeDesc,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"min": schema.StringAttribute{Computed: true, Description: "The lowest version of the range."},
				"max": schema.StringAttribute{Computed: true, Description: "The highest version of the range."},
			},
		},
	}
	return attrs
}

// expandEnforceConsistentCaseSettings adds every extra setting that is set to the settings map.
// An unset attribute is left out, which the service stores as null.
func expandEnforceConsistentCaseSettings(ctx context.Context, model *enforceConsistentCaseModel, settings map[string]interface{}) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, s := range caseEnforceBoolSettings {
		if v := s.field(model); !v.IsNull() && !v.IsUnknown() {
			settings[s.key] = v.ValueBool()
		}
	}
	for _, s := range caseEnforceIntSettings {
		if v := s.field(model); !v.IsNull() && !v.IsUnknown() {
			settings[s.key] = v.ValueInt64()
		}
	}
	if !model.GvfsExemptUsers.IsNull() && !model.GvfsExemptUsers.IsUnknown() {
		var users []string
		diags.Append(model.GvfsExemptUsers.ElementsAs(ctx, &users, false)...)
		if users == nil {
			users = []string{}
		}
		settings["gvfsExemptUsers"] = users
	}
	if !model.GvfsAllowedVersionRanges.IsNull() && !model.GvfsAllowedVersionRanges.IsUnknown() {
		var ranges []caseEnforceVersionRangeModel
		diags.Append(model.GvfsAllowedVersionRanges.ElementsAs(ctx, &ranges, false)...)
		out := make([]map[string]interface{}, 0, len(ranges))
		for _, r := range ranges {
			bounds := map[string]interface{}{}
			if !r.Min.IsNull() && !r.Min.IsUnknown() {
				bounds["min"] = r.Min.ValueString()
			}
			if !r.Max.IsNull() && !r.Max.IsUnknown() {
				bounds["max"] = r.Max.ValueString()
			}
			out = append(out, bounds)
		}
		settings["gvfsAllowedVersionRanges"] = out
	}
	return diags
}

// flattenEnforceConsistentCaseSettings reads the extra settings from the raw settings map.
// A key the service holds as null (or does not return) is null in state.
func flattenEnforceConsistentCaseSettings(ctx context.Context, model *enforceConsistentCaseModel, raw map[string]interface{}) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, s := range caseEnforceBoolSettings {
		target := s.field(model)
		*target = types.BoolNull()
		switch v := raw[s.key].(type) {
		case nil:
		case bool:
			*target = types.BoolValue(v)
		default:
			diags.AddError("Invalid policy settings", fmt.Sprintf("setting %s is %T, want a boolean", s.key, v))
		}
	}
	for _, s := range caseEnforceIntSettings {
		target := s.field(model)
		*target = types.Int64Null()
		switch v := raw[s.key].(type) {
		case nil:
		case float64:
			if v != math.Trunc(v) {
				diags.AddError("Invalid policy settings", fmt.Sprintf("setting %s is %v, want an integer", s.key, v))
				continue
			}
			*target = types.Int64Value(int64(v))
		default:
			diags.AddError("Invalid policy settings", fmt.Sprintf("setting %s is %T, want an integer", s.key, v))
		}
	}

	model.GvfsExemptUsers = types.ListNull(types.StringType)
	switch v := raw["gvfsExemptUsers"].(type) {
	case nil:
	case []interface{}:
		users := make([]string, 0, len(v))
		for _, u := range v {
			str, ok := u.(string)
			if !ok {
				diags.AddError("Invalid policy settings", fmt.Sprintf("setting gvfsExemptUsers holds a %T, want a string", u))
				continue
			}
			users = append(users, str)
		}
		list, d := types.ListValueFrom(ctx, types.StringType, users)
		diags.Append(d...)
		model.GvfsExemptUsers = list
	default:
		diags.AddError("Invalid policy settings", fmt.Sprintf("setting gvfsExemptUsers is %T, want a list", v))
	}

	model.GvfsAllowedVersionRanges = types.ListNull(caseEnforceVersionRangeType)
	switch v := raw["gvfsAllowedVersionRanges"].(type) {
	case nil:
	case []interface{}:
		ranges := make([]caseEnforceVersionRangeModel, 0, len(v))
		for i, item := range v {
			entry, ok := item.(map[string]interface{})
			if !ok {
				diags.AddAttributeError(path.Root("gvfs_allowed_version_ranges"), "Invalid policy settings",
					fmt.Sprintf("setting gvfsAllowedVersionRanges[%d] is %T, want an object", i, item))
				continue
			}
			minV, err := caseEnforceVersionString(entry["min"])
			if err != nil {
				diags.AddError("Invalid policy settings", fmt.Sprintf("gvfsAllowedVersionRanges[%d].min: %s", i, err))
			}
			maxV, err := caseEnforceVersionString(entry["max"])
			if err != nil {
				diags.AddError("Invalid policy settings", fmt.Sprintf("gvfsAllowedVersionRanges[%d].max: %s", i, err))
			}
			ranges = append(ranges, caseEnforceVersionRangeModel{Min: minV, Max: maxV})
		}
		list, d := types.ListValueFrom(ctx, caseEnforceVersionRangeType, ranges)
		diags.Append(d...)
		model.GvfsAllowedVersionRanges = list
	default:
		diags.AddError("Invalid policy settings", fmt.Sprintf("setting gvfsAllowedVersionRanges is %T, want a list", v))
	}
	return diags
}

// caseEnforceVersionString renders a version the service returns, either as a
// string or as an object of major, minor, build and revision numbers, in the
// four-part form the resource accepts. A null bound is a null string.
func caseEnforceVersionString(raw interface{}) (types.String, error) {
	switch v := raw.(type) {
	case nil:
		return types.StringNull(), nil
	case string:
		return types.StringValue(v), nil
	case map[string]interface{}:
		parts := make([]int64, 0, 4)
		for _, k := range []string{"major", "minor", "build", "revision"} {
			f, ok := v[k].(float64)
			if !ok {
				return types.StringNull(), fmt.Errorf("version has no numeric %s", k)
			}
			parts = append(parts, int64(f))
		}
		return types.StringValue(fmt.Sprintf("%d.%d.%d.%d", parts[0], parts[1], parts[2], parts[3])), nil
	default:
		return types.StringNull(), fmt.Errorf("version is %T, want a string or an object", raw)
	}
}
