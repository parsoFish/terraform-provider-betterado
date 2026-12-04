package extensionmanagement

import (
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/gallery"
)

// Attribute types of the computed nested attributes of betterado_extension_install.
var (
	extensionInstallFileAttrTypes = map[string]attr.Type{
		"asset_type": types.StringType,
		"source":     types.StringType,
	}
	extensionInstallLicensingAttrTypes = map[string]attr.Type{
		"id":       types.StringType,
		"behavior": types.StringType,
	}
	extensionInstallIssueAttrTypes = map[string]attr.Type{
		"message": types.StringType,
		"source":  types.StringType,
		"type":    types.StringType,
	}
	extensionInstallCallbackAttrTypes = map[string]attr.Type{
		"post_disable":   types.StringType,
		"post_enable":    types.StringType,
		"post_install":   types.StringType,
		"post_uninstall": types.StringType,
		"post_update":    types.StringType,
		"pre_install":    types.StringType,
		"version_check":  types.StringType,
	}
)

// extensionInstallTimeLayout is the layout the service uses for timestamps (UTC, millisecond precision where present).
const extensionInstallTimeLayout = time.RFC3339Nano

// extensionInstallStringPtr maps an optional API string to a state value (null when absent).
func extensionInstallStringPtr(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func extensionInstallTimePtr(v *azuredevops.Time) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(v.Time.UTC().Format(extensionInstallTimeLayout))
}

func extensionInstallStringList(v *[]string) types.List {
	elems := []attr.Value{}
	if v != nil {
		for _, s := range *v {
			elems = append(elems, types.StringValue(s))
		}
	}
	return types.ListValueMust(types.StringType, elems)
}

func extensionInstallObjectList(objType map[string]attr.Type, elems []attr.Value) types.List {
	return types.ListValueMust(types.ObjectType{AttrTypes: objType}, elems)
}

// extensionInstallIsDisabled reports whether a comma separated ExtensionStateFlags value contains the disabled flag.
func extensionInstallIsDisabled(flags *extensionmanagement.ExtensionStateFlags) bool {
	if flags == nil {
		return false
	}
	for _, flag := range strings.Split(string(*flags), ",") {
		if strings.EqualFold(strings.TrimSpace(flag), string(extensionmanagement.ExtensionStateFlagsValues.Disabled)) {
			return true
		}
	}
	return false
}

// flattenExtensionInstallDetails fills the server-computed attributes from an InstalledExtension.
func flattenExtensionInstallDetails(model *extensionInstallModel, ext *extensionmanagement.InstalledExtension) {
	model.ExtensionName = extensionInstallStringPtr(ext.ExtensionName)
	model.PublisherName = extensionInstallStringPtr(ext.PublisherName)
	model.Scope = extensionInstallStringList(ext.Scopes)
	model.BaseURI = extensionInstallStringPtr(ext.BaseUri)
	model.FallbackBaseURI = extensionInstallStringPtr(ext.FallbackBaseUri)
	model.MarketplaceBaseURI = extensionInstallStringPtr(ext.MarketplaceBaseUri)
	model.Demands = extensionInstallStringList(ext.Demands)
	model.RestrictedTo = extensionInstallStringList(ext.RestrictedTo)
	model.Language = extensionInstallStringPtr(ext.Language)
	model.LastPublished = extensionInstallTimePtr(ext.LastPublished)

	model.ManifestVersion = types.Float64Null()
	if ext.ManifestVersion != nil {
		model.ManifestVersion = types.Float64Value(*ext.ManifestVersion)
	}
	model.ServiceInstanceType = types.StringNull()
	if ext.ServiceInstanceType != nil {
		model.ServiceInstanceType = types.StringValue(ext.ServiceInstanceType.String())
	}
	model.RegistrationID = types.StringNull()
	if ext.RegistrationId != nil {
		model.RegistrationID = types.StringValue(ext.RegistrationId.String())
	}
	model.Flags = types.StringNull()
	if ext.Flags != nil {
		model.Flags = types.StringValue(string(*ext.Flags))
	}

	model.EventCallbacks = flattenExtensionInstallCallbacks(ext.EventCallbacks)
	model.Files = flattenExtensionInstallFiles(ext.Files)
	model.Licensing = flattenExtensionInstallLicensing(ext.Licensing)

	model.InstallStateFlags = types.StringNull()
	model.InstallStateLastUpdated = types.StringNull()
	if ext.InstallState != nil {
		if ext.InstallState.Flags != nil {
			model.InstallStateFlags = types.StringValue(string(*ext.InstallState.Flags))
		}
		model.InstallStateLastUpdated = extensionInstallTimePtr(ext.InstallState.LastUpdated)
	}
}

// flattenExtensionInstallState overlays what only the extension-states route reports: the time of the last
// version check and the installation issues.
func flattenExtensionInstallState(model *extensionInstallModel, state *extensionmanagement.ExtensionState) {
	model.LastVersionCheck = types.StringNull()
	issues := []attr.Value{}
	if state != nil {
		model.LastVersionCheck = extensionInstallTimePtr(state.LastVersionCheck)
		if state.InstallationIssues != nil {
			for _, issue := range *state.InstallationIssues {
				issueType := types.StringNull()
				if issue.Type != nil {
					issueType = types.StringValue(string(*issue.Type))
				}
				issues = append(issues, types.ObjectValueMust(extensionInstallIssueAttrTypes, map[string]attr.Value{
					"message": extensionInstallStringPtr(issue.Message),
					"source":  extensionInstallStringPtr(issue.Source),
					"type":    issueType,
				}))
			}
		}
	}
	model.InstallStateInstallationIssues = extensionInstallObjectList(extensionInstallIssueAttrTypes, issues)
}

func flattenExtensionInstallCallbacks(cb *extensionmanagement.ExtensionEventCallbackCollection) types.Object {
	if cb == nil {
		return types.ObjectNull(extensionInstallCallbackAttrTypes)
	}
	uri := func(c *extensionmanagement.ExtensionEventCallback) attr.Value {
		if c == nil {
			return types.StringNull()
		}
		return extensionInstallStringPtr(c.Uri)
	}
	return types.ObjectValueMust(extensionInstallCallbackAttrTypes, map[string]attr.Value{
		"post_disable":   uri(cb.PostDisable),
		"post_enable":    uri(cb.PostEnable),
		"post_install":   uri(cb.PostInstall),
		"post_uninstall": uri(cb.PostUninstall),
		"post_update":    uri(cb.PostUpdate),
		"pre_install":    uri(cb.PreInstall),
		"version_check":  uri(cb.VersionCheck),
	})
}

func flattenExtensionInstallFiles(files *[]gallery.ExtensionFile) types.List {
	elems := []attr.Value{}
	if files != nil {
		for _, f := range *files {
			elems = append(elems, types.ObjectValueMust(extensionInstallFileAttrTypes, map[string]attr.Value{
				"asset_type": extensionInstallStringPtr(f.AssetType),
				"source":     extensionInstallStringPtr(f.Source),
			}))
		}
	}
	return extensionInstallObjectList(extensionInstallFileAttrTypes, elems)
}

func flattenExtensionInstallLicensing(l *extensionmanagement.ExtensionLicensing) types.List {
	elems := []attr.Value{}
	if l != nil && l.Overrides != nil {
		for _, o := range *l.Overrides {
			behavior := types.StringNull()
			if o.Behavior != nil {
				behavior = types.StringValue(string(*o.Behavior))
			}
			elems = append(elems, types.ObjectValueMust(extensionInstallLicensingAttrTypes, map[string]attr.Value{
				"id":       extensionInstallStringPtr(o.Id),
				"behavior": behavior,
			}))
		}
	}
	return extensionInstallObjectList(extensionInstallLicensingAttrTypes, elems)
}
