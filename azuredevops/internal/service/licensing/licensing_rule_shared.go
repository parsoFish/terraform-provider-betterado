package licensing

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
)

// licensingExtensionRuleModel is one extension a group rule assigns.
type licensingExtensionRuleModel struct {
	ExtensionID types.String `tfsdk:"extension_id"`
	Status      types.String `tfsdk:"status"`
}

// licensingRuleModel is the licence rule of one group, as the lookup data
// source lists it.
type licensingRuleModel struct {
	SubjectDescriptor types.String                  `tfsdk:"subject_descriptor"`
	License           types.String                  `tfsdk:"license"`
	Status            types.String                  `tfsdk:"status"`
	LastExecuted      types.String                  `tfsdk:"last_executed"`
	LastUpdated       types.String                  `tfsdk:"last_updated"`
	ExtensionRules    []licensingExtensionRuleModel `tfsdk:"extension_rules"`
}

// licensingRuleAttributes are the computed attributes every group licensing
// rule carries.
func licensingRuleAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"license": schema.StringAttribute{
			Computed:    true,
			Description: "The licence the rule gives the members of the group, as <source>-<type> (for example Account-Express). Null when the group has no rule.",
		},
		"status": schema.StringAttribute{
			Computed:    true,
			Description: "The status of the rule: applyPending, applied, incompatible or unableToApply. Null when the group has no rule.",
		},
		"last_executed": schema.StringAttribute{
			Computed:    true,
			Description: "The time the rule last ran, in RFC 3339 format, whether or not it changed anything.",
		},
		"last_updated": schema.StringAttribute{
			Computed:    true,
			Description: "The time the rule was last changed, in RFC 3339 format.",
		},
		"extension_rules": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The extensions the rule assigns to the members of the group, in the order the service returns them.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"extension_id": schema.StringAttribute{Computed: true, Description: "The gallery id of the extension, <publisher>.<extension>."},
				"status":       schema.StringAttribute{Computed: true, Description: "The status of the extension rule."},
			}},
		},
	}
}

// licensingRuleHasContent reports whether the service sent a rule: a group
// without one is answered with a null body, which decodes to an empty struct.
func licensingRuleHasContent(rule *licensingrule.GroupLicensingRule) bool {
	return rule != nil && (rule.LicenseRule != nil || (rule.ExtensionRules != nil && len(*rule.ExtensionRules) > 0))
}

// licensingFlattenRule maps an API rule to the state model. The descriptor
// is the one asked for when the service does not echo it.
func licensingFlattenRule(descriptor string, rule *licensingrule.GroupLicensingRule) licensingRuleModel {
	out := licensingRuleModel{
		SubjectDescriptor: types.StringValue(descriptor),
		License:           types.StringNull(),
		Status:            types.StringNull(),
		LastExecuted:      types.StringNull(),
		LastUpdated:       types.StringNull(),
		ExtensionRules:    []licensingExtensionRuleModel{},
	}
	if rule == nil {
		return out
	}
	if rule.SubjectDescriptor != nil && *rule.SubjectDescriptor != "" {
		out.SubjectDescriptor = types.StringValue(*rule.SubjectDescriptor)
	}
	if lr := rule.LicenseRule; lr != nil {
		out.License = types.StringPointerValue(lr.License)
		out.Status = licensingStringOf(lr.Status)
		out.LastExecuted = licensingTimeString(lr.LastExecuted)
		out.LastUpdated = licensingTimeString(lr.LastUpdated)
	}
	if rule.ExtensionRules != nil {
		for _, er := range *rule.ExtensionRules {
			out.ExtensionRules = append(out.ExtensionRules, licensingExtensionRuleModel{
				ExtensionID: types.StringPointerValue(er.ExtensionId),
				Status:      licensingStringOf(er.Status),
			})
		}
	}
	return out
}
