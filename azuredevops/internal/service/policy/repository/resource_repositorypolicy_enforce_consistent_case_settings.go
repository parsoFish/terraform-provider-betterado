package repository

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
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

// caseEnforceSetting describes one boolean or integer settings key.
type caseEnforceSetting struct {
	attr string
	key  string
	desc string
}

var caseEnforceBoolSettings = []caseEnforceSetting{
	{"copilot_reviewer_enabled", "copilotReviewerEnabled", "Whether the Copilot reviewer is enabled for pull requests."},
	{"detect_rename_false_positives_by_default", "detectRenameFalsePositivesByDefault", "Whether rename detection filters out false positives by default."},
	{"gvfs_only", "gvfsOnly", "Whether only GVFS (Git Virtual File System) clients may use the repositories."},
	{"inherit_pull_request_creation_mode", "inheritPullRequestCreationMode", "Whether repositories inherit the pull request creation mode of the project."},
	{"optimized_by_default", "optimizedByDefault", "Whether new repositories are optimized by default."},
	{"reject_dot_git", "rejectDotGit", "Whether a push that adds a .git folder is rejected."},
	{"repo_pull_request_as_draft_by_default", "repoPullRequestAsDraftByDefault", "Whether pull requests are created as drafts by default."},
	{"repo_pull_request_auto_complete_by_default", "repoPullRequestAutoCompleteByDefault", "Whether pull requests are set to auto-complete by default."},
	{"revert_enabled", "revertEnabled", "Whether reverting a pull request is enabled."},
	{"strict_vote_mode", "strictVoteMode", "Whether strict vote mode is on."},
}

var caseEnforceIntSettings = []caseEnforceSetting{
	{"allowed_fork_targets", "allowedForkTargets", "The service's numeric AllowedForkTargets value, which limits where repositories may be forked. The service does not publish the members of this enumeration."},
	{"breadcrumb_days", "breadcrumbDays", "The number of days a breadcrumb is kept."},
	{"copilot_review_effort_level", "copilotReviewEffortLevel", "The service's numeric CopilotReviewEffortLevel value. The service does not publish the members of this enumeration."},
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

// caseEnforceSettingFields are the fields of the extra settings. Each is
// Optional only: a key a write omits is returned as null, so null means unset.
func caseEnforceSettingFields() []policybase.Field {
	fields := make([]policybase.Field, 0, len(caseEnforceBoolSettings)+len(caseEnforceIntSettings)+2)
	for _, s := range caseEnforceBoolSettings {
		fields = append(fields, policybase.Field{
			Attr: s.attr, Key: s.key, Nullable: true,
			Schema:          rschema.BoolAttribute{Optional: true, Description: s.desc},
			DataDescription: s.desc,
		})
	}
	for _, s := range caseEnforceIntSettings {
		fields = append(fields, policybase.Field{
			Attr: s.attr, Key: s.key, Nullable: true,
			Schema:          rschema.Int64Attribute{Optional: true, Description: s.desc},
			DataDescription: s.desc,
		})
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
	return append(
		fields,
		policybase.Field{
			Attr: "gvfs_exempt_users", Key: "gvfsExemptUsers",
			Schema: rschema.ListAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: caseEnforceExemptUsersDesc,
				Validators: []validator.List{
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(caseEnforceGuidRegexp, "must be a lowercase GUID, for example 5f7d94c9-9bbd-4dd1-9ad7-b203eb2e21d9")),
				},
			},
			DataDescription: caseEnforceExemptUsersDesc,
			Encode:          caseEnforceEncodeExemptUsers,
			Decode:          caseEnforceDecodeExemptUsers,
		},
		policybase.Field{
			Attr: "gvfs_allowed_version_ranges", Key: "gvfsAllowedVersionRanges",
			Schema: rschema.ListNestedAttribute{
				Optional:    true,
				Description: caseEnforceVersionRangeDesc,
				NestedObject: rschema.NestedAttributeObject{
					Attributes: map[string]rschema.Attribute{
						"min": versionBound("lowest"),
						"max": versionBound("highest"),
					},
				},
			},
			DataSchema: dschema.ListNestedAttribute{
				Computed:    true,
				Description: caseEnforceVersionRangeDesc,
				NestedObject: dschema.NestedAttributeObject{
					Attributes: map[string]dschema.Attribute{
						"min": dschema.StringAttribute{Computed: true, Description: "The lowest version of the range."},
						"max": dschema.StringAttribute{Computed: true, Description: "The highest version of the range."},
					},
				},
			},
			Encode: caseEnforceEncodeVersionRanges,
			Decode: caseEnforceDecodeVersionRanges,
		},
	)
}

// caseEnforceEncodeExemptUsers sends gvfs_exempt_users when it is set.
func caseEnforceEncodeExemptUsers(ctx context.Context, in policybase.Values, out map[string]any) diag.Diagnostics {
	var diags diag.Diagnostics
	v := in.List("gvfs_exempt_users")
	if v.IsNull() || v.IsUnknown() {
		return diags
	}
	var users []string
	diags.Append(v.ElementsAs(ctx, &users, false)...)
	if users == nil {
		users = []string{}
	}
	out["gvfsExemptUsers"] = users
	return diags
}

// caseEnforceEncodeVersionRanges sends gvfs_allowed_version_ranges when it is
// set; a bound that is unset is left out.
func caseEnforceEncodeVersionRanges(ctx context.Context, in policybase.Values, out map[string]any) diag.Diagnostics {
	var diags diag.Diagnostics
	v := in.List("gvfs_allowed_version_ranges")
	if v.IsNull() || v.IsUnknown() {
		return diags
	}
	var ranges []caseEnforceVersionRangeModel
	diags.Append(v.ElementsAs(ctx, &ranges, false)...)
	encoded := make([]map[string]interface{}, 0, len(ranges))
	for _, r := range ranges {
		bounds := map[string]interface{}{}
		if !r.Min.IsNull() && !r.Min.IsUnknown() {
			bounds["min"] = r.Min.ValueString()
		}
		if !r.Max.IsNull() && !r.Max.IsUnknown() {
			bounds["max"] = r.Max.ValueString()
		}
		encoded = append(encoded, bounds)
	}
	out["gvfsAllowedVersionRanges"] = encoded
	return diags
}

// caseEnforceDecodeExemptUsers reads gvfsExemptUsers; a key the service holds
// as null, or does not return, is null.
func caseEnforceDecodeExemptUsers(ctx context.Context, _ *policy.PolicyConfiguration, raw map[string]any) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	switch v := raw["gvfsExemptUsers"].(type) {
	case nil:
		return types.ListNull(types.StringType), diags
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
		return list, diags
	default:
		diags.AddError("Invalid policy settings", fmt.Sprintf("setting gvfsExemptUsers is %T, want a list", v))
		return types.ListNull(types.StringType), diags
	}
}

// caseEnforceDecodeVersionRanges reads gvfsAllowedVersionRanges; a key the
// service holds as null, or does not return, is null.
func caseEnforceDecodeVersionRanges(ctx context.Context, _ *policy.PolicyConfiguration, raw map[string]any) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	switch v := raw["gvfsAllowedVersionRanges"].(type) {
	case nil:
		return types.ListNull(caseEnforceVersionRangeType), diags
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
		return list, diags
	default:
		diags.AddError("Invalid policy settings", fmt.Sprintf("setting gvfsAllowedVersionRanges is %T, want a list", v))
		return types.ListNull(caseEnforceVersionRangeType), diags
	}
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
