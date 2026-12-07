package extension

import (
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The descriptions of the attributes read from the service, shared by the resource and the data source.
const (
	extensionDescBaseURI             = "The CDN base URI of the installed version, which the relative URIs of the extension are resolved against."
	extensionDescFallbackBaseURI     = "The secondary base URI of the installed version."
	extensionDescMarketplaceBaseURI  = "The Marketplace base URI of the installed version."
	extensionDescDemands             = "The explicit demands the extension declares."
	extensionDescEventCallbacks      = "The endpoints the service calls when an event of the extension occurs. Each attribute is the URI of one callback, null when the extension declares none."
	extensionDescFiles               = "The asset files of the installed version."
	extensionDescFlags               = "The extension flags, a comma-separated list of `builtIn` and `trusted`."
	extensionDescLanguage            = "The language culture name set by the Marketplace."
	extensionDescLicensing           = "How the extension behaves with respect to licensing."
	extensionDescManifestVersion     = "The version of the extension manifest format."
	extensionDescRestrictedTo        = "The default user claims that restrict the visibility of the extension's contributions."
	extensionDescServiceInstanceType = "The ID of the service instance type that must be available to the organization for the extension to be installed."
	extensionDescLastPublished       = "The time the extension was last published to the Marketplace, in RFC 3339 format."
	extensionDescRegistrationID      = "The unique registration ID of the extension."
	extensionDescStateLastUpdated    = "The time the installation was last updated, in RFC 3339 format."
	extensionDescStateIssues         = "The warnings and errors found when the extension was installed."
	extensionDescStateFlags          = "The state flags of the installation, a comma-separated list such as `none`, `disabled` or `builtIn, multiVersion, trusted`."
	extensionDescLastVersionCheck    = "The time the service last checked for a new version of the extension, in RFC 3339 format."
)

// extensionResourceDetailAttributes returns the computed attributes of betterado_extension that
// are read from the service.
func extensionResourceDetailAttributes() map[string]schema.Attribute {
	callback := func(description string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	return map[string]schema.Attribute{
		"base_uri":             schema.StringAttribute{Computed: true, Description: extensionDescBaseURI},
		"fallback_base_uri":    schema.StringAttribute{Computed: true, Description: extensionDescFallbackBaseURI},
		"marketplace_base_uri": schema.StringAttribute{Computed: true, Description: extensionDescMarketplaceBaseURI},
		"demands": schema.ListAttribute{
			Computed: true, ElementType: types.StringType, Description: extensionDescDemands,
		},
		"event_callbacks": schema.SingleNestedAttribute{
			Computed:    true,
			Description: extensionDescEventCallbacks,
			Attributes: map[string]schema.Attribute{
				"post_disable":   callback("The URI called after the extension is disabled."),
				"post_enable":    callback("The URI called after the extension is enabled."),
				"post_install":   callback("The URI called after the extension is installed."),
				"post_uninstall": callback("The URI called after the extension is uninstalled."),
				"post_update":    callback("The URI called after the extension is updated."),
				"pre_install":    callback("The URI called before the extension is installed."),
				"version_check":  callback("The URI called to determine the version of a multi-version extension."),
			},
		},
		"files": schema.ListNestedAttribute{
			Computed:    true,
			Description: extensionDescFiles,
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"asset_type": schema.StringAttribute{Computed: true, Description: "The asset type of the file."},
				"source":     schema.StringAttribute{Computed: true, Description: "The URL of the file."},
			}},
		},
		"flags":    schema.StringAttribute{Computed: true, Description: extensionDescFlags},
		"language": schema.StringAttribute{Computed: true, Description: extensionDescLanguage},
		"licensing": schema.SingleNestedAttribute{
			Computed:    true,
			Description: extensionDescLicensing,
			Attributes: map[string]schema.Attribute{
				"overrides": schema.ListNestedAttribute{
					Computed:    true,
					Description: "The contributions whose licensing behavior deviates from the default.",
					NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
						"id":       schema.StringAttribute{Computed: true, Description: "The fully qualified contribution ID."},
						"behavior": schema.StringAttribute{Computed: true, Description: "How the inclusion of the contribution changes with licensing."},
					}},
				},
			},
		},
		"manifest_version": schema.Float64Attribute{Computed: true, Description: extensionDescManifestVersion},
		"restricted_to": schema.ListAttribute{
			Computed: true, ElementType: types.StringType, Description: extensionDescRestrictedTo,
		},
		"service_instance_type": schema.StringAttribute{Computed: true, Description: extensionDescServiceInstanceType},
		"last_published":        schema.StringAttribute{Computed: true, Description: extensionDescLastPublished},
		"registration_id": schema.StringAttribute{
			Computed:      true,
			Description:   extensionDescRegistrationID,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"install_state_last_updated": schema.StringAttribute{Computed: true, Description: extensionDescStateLastUpdated},
		"install_state_installation_issues": schema.ListNestedAttribute{
			Computed:    true,
			Description: extensionDescStateIssues,
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"message": schema.StringAttribute{Computed: true, Description: "The message of the issue."},
				"source":  schema.StringAttribute{Computed: true, Description: "The source of the issue, for example `Demands`."},
				"type":    schema.StringAttribute{Computed: true, Description: "The type of the issue, `warning` or `error`."},
			}},
		},
		"install_state_flags": schema.StringAttribute{Computed: true, Description: extensionDescStateFlags},
		"last_version_check":  schema.StringAttribute{Computed: true, Description: extensionDescLastVersionCheck},
	}
}

// extensionDataDetailAttributes returns the same attributes for the betterado_extension data source.
func extensionDataDetailAttributes() map[string]dschema.Attribute {
	callback := func(description string) dschema.Attribute {
		return dschema.StringAttribute{Computed: true, Description: description}
	}
	return map[string]dschema.Attribute{
		"base_uri":             dschema.StringAttribute{Computed: true, Description: extensionDescBaseURI},
		"fallback_base_uri":    dschema.StringAttribute{Computed: true, Description: extensionDescFallbackBaseURI},
		"marketplace_base_uri": dschema.StringAttribute{Computed: true, Description: extensionDescMarketplaceBaseURI},
		"demands": dschema.ListAttribute{
			Computed: true, ElementType: types.StringType, Description: extensionDescDemands,
		},
		"event_callbacks": dschema.SingleNestedAttribute{
			Computed:    true,
			Description: extensionDescEventCallbacks,
			Attributes: map[string]dschema.Attribute{
				"post_disable":   callback("The URI called after the extension is disabled."),
				"post_enable":    callback("The URI called after the extension is enabled."),
				"post_install":   callback("The URI called after the extension is installed."),
				"post_uninstall": callback("The URI called after the extension is uninstalled."),
				"post_update":    callback("The URI called after the extension is updated."),
				"pre_install":    callback("The URI called before the extension is installed."),
				"version_check":  callback("The URI called to determine the version of a multi-version extension."),
			},
		},
		"files": dschema.ListNestedAttribute{
			Computed:    true,
			Description: extensionDescFiles,
			NestedObject: dschema.NestedAttributeObject{Attributes: map[string]dschema.Attribute{
				"asset_type": dschema.StringAttribute{Computed: true, Description: "The asset type of the file."},
				"source":     dschema.StringAttribute{Computed: true, Description: "The URL of the file."},
			}},
		},
		"flags":    dschema.StringAttribute{Computed: true, Description: extensionDescFlags},
		"language": dschema.StringAttribute{Computed: true, Description: extensionDescLanguage},
		"licensing": dschema.SingleNestedAttribute{
			Computed:    true,
			Description: extensionDescLicensing,
			Attributes: map[string]dschema.Attribute{
				"overrides": dschema.ListNestedAttribute{
					Computed:    true,
					Description: "The contributions whose licensing behavior deviates from the default.",
					NestedObject: dschema.NestedAttributeObject{Attributes: map[string]dschema.Attribute{
						"id":       dschema.StringAttribute{Computed: true, Description: "The fully qualified contribution ID."},
						"behavior": dschema.StringAttribute{Computed: true, Description: "How the inclusion of the contribution changes with licensing."},
					}},
				},
			},
		},
		"manifest_version": dschema.Float64Attribute{Computed: true, Description: extensionDescManifestVersion},
		"restricted_to": dschema.ListAttribute{
			Computed: true, ElementType: types.StringType, Description: extensionDescRestrictedTo,
		},
		"service_instance_type":      dschema.StringAttribute{Computed: true, Description: extensionDescServiceInstanceType},
		"last_published":             dschema.StringAttribute{Computed: true, Description: extensionDescLastPublished},
		"registration_id":            dschema.StringAttribute{Computed: true, Description: extensionDescRegistrationID},
		"install_state_last_updated": dschema.StringAttribute{Computed: true, Description: extensionDescStateLastUpdated},
		"install_state_installation_issues": dschema.ListNestedAttribute{
			Computed:    true,
			Description: extensionDescStateIssues,
			NestedObject: dschema.NestedAttributeObject{Attributes: map[string]dschema.Attribute{
				"message": dschema.StringAttribute{Computed: true, Description: "The message of the issue."},
				"source":  dschema.StringAttribute{Computed: true, Description: "The source of the issue, for example `Demands`."},
				"type":    dschema.StringAttribute{Computed: true, Description: "The type of the issue, `warning` or `error`."},
			}},
		},
		"install_state_flags": dschema.StringAttribute{Computed: true, Description: extensionDescStateFlags},
		"last_version_check":  dschema.StringAttribute{Computed: true, Description: extensionDescLastVersionCheck},
	}
}
