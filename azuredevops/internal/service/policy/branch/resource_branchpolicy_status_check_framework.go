package branch

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// statusCheckAuthorIDPattern matches a GUID.
var statusCheckAuthorIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// statusCheckApplicabilityConditional is the service's policyApplicability
// value of a status check that applies only when the status is posted.
const statusCheckApplicabilityConditional = 1

// statusCheckSpec describes betterado_branch_policy_status_check. It differs
// from the other branch policies in is_enterprise_managed (defaulted and always
// sent), in the time layout of created_date, and in how the data source finds
// its configuration (see datasource_branchpolicy_status_check_framework.go).
var statusCheckSpec = policybase.Spec{
	TypeSuffix:           "_branch_policy_status_check",
	TypeID:               StatusCheck,
	Subject:              "branch policy status check",
	CreateNamesMissingID: true,
	Layout: policybase.SettingsBlock{
		CountError: func(count int) diag.Diagnostic {
			return diag.NewErrorDiagnostic("Invalid settings",
				fmt.Sprintf("exactly one settings block is required, got %d", count))
		},
		DataSettings: "The status check settings, decoded to the attributes of the resource.",
	},
	SendEnterpriseManagedAlways: true,
	CreatedDateLayout:           time.RFC3339,
	CommonOverrides: map[string]rschema.Attribute{
		"is_enterprise_managed": rschema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     policybase.StaticBool(false),
			Description: "When true the policy requires the Manage Enterprise Policies permission to edit or delete.",
		},
		"revision": rschema.Int64Attribute{
			Computed:    true,
			Description: "The server-assigned revision number of the policy configuration; it increases with every update.",
		},
		"created_date": rschema.StringAttribute{
			Computed:    true,
			Description: "The RFC 3339 timestamp of the current revision; the service resets it on every update.",
		},
	},
	Fields: []policybase.Field{
		{Attr: "name", Key: "statusName", Schema: rschema.StringAttribute{Required: true}},
		{Attr: "genre", Key: "statusGenre", Schema: defaultedStringSetting("")},
		{
			Attr: "author_id", Key: "authorId",
			Schema: rschema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  policybase.StaticString(""),
				Validators: []validator.String{
					stringvalidator.Any(
						stringvalidator.OneOf(""),
						stringvalidator.RegexMatches(statusCheckAuthorIDPattern, "must be empty or a valid UUID"),
					),
				},
			},
		},
		{Attr: "invalidate_on_update", Key: "invalidateOnSourceUpdate", Schema: boolSetting(false)},
		{
			Attr: "applicability", Key: "policyApplicability",
			Schema: rschema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    policybase.StaticString("default"),
				Validators: []validator.String{stringvalidator.OneOf("default", "conditional")},
			},
			Encode: func(_ context.Context, in policybase.Values, out map[string]any) diag.Diagnostics {
				if in.String("applicability").ValueString() == "conditional" {
					out["policyApplicability"] = statusCheckApplicabilityConditional
				}
				return nil
			},
			Decode: statusCheckDecodeApplicability,
		},
		{
			Attr: "filename_patterns", Key: "filenamePatterns",
			Schema: stringListSetting(),
			Decode: statusCheckDecodeFilenamePatterns,
		},
		{Attr: "display_name", Key: "defaultDisplayName", Schema: defaultedStringSetting("")},
	},
}

// statusCheckDecodeApplicability reads policyApplicability: absent or 0 is
// "default", 1 is "conditional"; anything but a number is refused.
func statusCheckDecodeApplicability(_ context.Context, _ *policy.PolicyConfiguration, raw map[string]any) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	applicability := "default"
	if v, ok := raw["policyApplicability"]; ok && v != nil {
		n, isNumber := v.(float64)
		if !isNumber {
			diags.AddError("Unexpected policy settings",
				fmt.Sprintf("policyApplicability is %T, expected a number", v))
			return nil, diags
		}
		if n == statusCheckApplicabilityConditional {
			applicability = "conditional"
		}
	}
	return types.StringValue(applicability), diags
}

// statusCheckDecodeFilenamePatterns reads filenamePatterns: absent is empty;
// anything but a list is refused.
func statusCheckDecodeFilenamePatterns(ctx context.Context, _ *policy.PolicyConfiguration, raw map[string]any) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	patterns := []string{}
	if v, ok := raw["filenamePatterns"]; ok && v != nil {
		slice, isSlice := v.([]interface{})
		if !isSlice {
			diags.AddError("Unexpected policy settings",
				fmt.Sprintf("filenamePatterns is %T, expected a list of strings", v))
			return nil, diags
		}
		for _, item := range slice {
			patterns = append(patterns, policybase.StringCoerce(item))
		}
	}
	list, d := types.ListValueFrom(ctx, types.StringType, patterns)
	diags.Append(d...)
	return list, diags
}

// NewStatusCheckResource returns the betterado_branch_policy_status_check resource.
func NewStatusCheckResource() resource.Resource { return policybase.NewResource(statusCheckSpec) }
