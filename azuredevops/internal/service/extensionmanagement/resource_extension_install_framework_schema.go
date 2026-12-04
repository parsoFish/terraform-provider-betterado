package extensionmanagement

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func extensionInstallComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func extensionInstallComputedStringList(description string) schema.ListAttribute {
	return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: description}
}

// extensionInstallSchemaAttributes returns the attributes added to betterado_extension_install beyond the
// original id, publisher_id, extension_id, version and disabled: the computed values the service reports for the
// installed extension and the two optional uninstall parameters. None of the computed values is pinned with a
// state-for-unknown modifier except registration_id, because a version change rewrites the others.
func extensionInstallSchemaAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"extension_name":       extensionInstallComputedString("The display name of the extension."),
		"publisher_name":       extensionInstallComputedString("The display name of the publisher."),
		"scope":                extensionInstallComputedStringList("The OAuth scopes the extension declares."),
		"base_uri":             extensionInstallComputedString("The base URI the relative URIs defined in the extension resolve against."),
		"fallback_base_uri":    extensionInstallComputedString("The secondary location used as base for relative URIs defined in the extension."),
		"marketplace_base_uri": extensionInstallComputedString("The Marketplace CDN base URI of the installed extension version."),
		"demands":              extensionInstallComputedStringList("The explicit demands the extension declares."),
		"event_callbacks": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The endpoints the extension manifest registers for extension lifecycle events. Each value is the callback URI, or null when the extension declares none.",
			Attributes: map[string]schema.Attribute{
				"post_disable":   extensionInstallComputedString("Called after the extension is disabled."),
				"post_enable":    extensionInstallComputedString("Called after the extension is enabled."),
				"post_install":   extensionInstallComputedString("Called after the extension is installed."),
				"post_uninstall": extensionInstallComputedString("Called after the extension is uninstalled."),
				"post_update":    extensionInstallComputedString("Called after the extension is updated."),
				"pre_install":    extensionInstallComputedString("Called before the extension is installed."),
				"version_check":  extensionInstallComputedString("Called to determine the version of a multi-version extension."),
			},
		},
		"files": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The asset files of the installed extension version.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"asset_type": extensionInstallComputedString("The asset type, for example `Microsoft.VisualStudio.Services.Icons.Default`."),
					"source":     extensionInstallComputedString("The URL the asset is served from."),
				},
			},
		},
		"flags":    extensionInstallComputedString("The extension-level flags, for example `builtIn` or `trusted`, comma separated. Null when none are set."),
		"language": extensionInstallComputedString("The language culture name set by the Marketplace."),
		"licensing": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The contributions whose licensing behaviour deviates from the default.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"id":       extensionInstallComputedString("The fully qualified contribution id."),
					"behavior": extensionInstallComputedString("How the contribution is included: `onlyIfLicensed`, `onlyIfUnlicensed` or `alwaysInclude`."),
				},
			},
		},
		"manifest_version": schema.Float64Attribute{
			Computed:    true,
			Description: "The version of the extension manifest format.",
		},
		"restricted_to":         extensionInstallComputedStringList("The default user claims that restrict the visibility of the extension's contributions."),
		"service_instance_type": extensionInstallComputedString("The service instance type (GUID) that must be available to the organization for the extension to be installed."),
		"last_published":        extensionInstallComputedString("When the extension was last published to the Marketplace (RFC 3339)."),
		"registration_id": schema.StringAttribute{
			Computed:    true,
			Description: "The unique registration id of the extension, shared by all of its versions.",
			PlanModifiers: []planmodifier.String{
				useStateForUnknownString(),
			},
		},
		"install_state_last_updated": extensionInstallComputedString("When the installation was last updated (RFC 3339)."),
		"install_state_installation_issues": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The warnings and errors found when the extension was installed. Empty when there are none.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"message": extensionInstallComputedString("The issue message."),
					"source":  extensionInstallComputedString("The source of the issue, for example `Demands`."),
					"type":    extensionInstallComputedString("The issue type: `warning` or `error`."),
				},
			},
		},
		"install_state_flags": extensionInstallComputedString("All installation state flags, comma separated, for example `none`, `disabled` or `multiVersion`. `disabled` is also surfaced as the disabled attribute."),
		"last_version_check":  extensionInstallComputedString("When the service last checked for a newer version of the extension (RFC 3339)."),
		"uninstall_reason": schema.StringAttribute{
			Optional:    true,
			Description: "The reason sent to the service when the extension is uninstalled on destroy. It is not read back from the service.",
		},
		"uninstall_reason_code": schema.StringAttribute{
			Optional:    true,
			Description: "The reason code sent to the service when the extension is uninstalled on destroy. It is not read back from the service.",
		},
	}
}

// extensionInstallUseStateForUnknownBoolModifier keeps the prior state value when the planned value is unknown,
// so that an update which does not mention the attribute does not reset it.
type extensionInstallUseStateForUnknownBoolModifier struct{}

func extensionInstallUseStateForUnknownBool() planmodifier.Bool {
	return extensionInstallUseStateForUnknownBoolModifier{}
}

func (m extensionInstallUseStateForUnknownBoolModifier) Description(_ context.Context) string {
	return "Uses prior state value when plan value is unknown."
}

func (m extensionInstallUseStateForUnknownBoolModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m extensionInstallUseStateForUnknownBoolModifier) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}
