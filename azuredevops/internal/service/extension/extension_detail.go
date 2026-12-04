package extension

import (
	"context"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmanagementextras"
)

// extensionDisabledFlag is the token of ExtensionStateFlags that marks a disabled extension.
var extensionDisabledFlag = string(extensionmanagement.ExtensionStateFlagsValues.Disabled)

// extensionEventCallbacksModel is the state of the event_callbacks object: the uri of each callback.
type extensionEventCallbacksModel struct {
	PostDisable   types.String `tfsdk:"post_disable"`
	PostEnable    types.String `tfsdk:"post_enable"`
	PostInstall   types.String `tfsdk:"post_install"`
	PostUninstall types.String `tfsdk:"post_uninstall"`
	PostUpdate    types.String `tfsdk:"post_update"`
	PreInstall    types.String `tfsdk:"pre_install"`
	VersionCheck  types.String `tfsdk:"version_check"`
}

type extensionFileModel struct {
	AssetType types.String `tfsdk:"asset_type"`
	Source    types.String `tfsdk:"source"`
}

type extensionLicensingOverrideModel struct {
	ID       types.String `tfsdk:"id"`
	Behavior types.String `tfsdk:"behavior"`
}

type extensionLicensingModel struct {
	Overrides types.List `tfsdk:"overrides"`
}

type extensionInstallIssueModel struct {
	Message types.String `tfsdk:"message"`
	Source  types.String `tfsdk:"source"`
	Type    types.String `tfsdk:"type"`
}

var (
	extensionEventCallbacksAttrTypes = map[string]attr.Type{
		"post_disable":   types.StringType,
		"post_enable":    types.StringType,
		"post_install":   types.StringType,
		"post_uninstall": types.StringType,
		"post_update":    types.StringType,
		"pre_install":    types.StringType,
		"version_check":  types.StringType,
	}
	extensionFileAttrTypes = map[string]attr.Type{
		"asset_type": types.StringType,
		"source":     types.StringType,
	}
	extensionLicensingOverrideAttrTypes = map[string]attr.Type{
		"id":       types.StringType,
		"behavior": types.StringType,
	}
	extensionLicensingAttrTypes = map[string]attr.Type{
		"overrides": types.ListType{ElemType: types.ObjectType{AttrTypes: extensionLicensingOverrideAttrTypes}},
	}
	extensionInstallIssueAttrTypes = map[string]attr.Type{
		"message": types.StringType,
		"source":  types.StringType,
		"type":    types.StringType,
	}
)

// extensionRead holds every attribute that is read from the service. The resource and the data
// source embed it, so both flatten one object the same way.
type extensionRead struct {
	Disabled                       types.Bool    `tfsdk:"disabled"`
	Version                        types.String  `tfsdk:"version"`
	ExtensionName                  types.String  `tfsdk:"extension_name"`
	PublisherName                  types.String  `tfsdk:"publisher_name"`
	Scope                          types.List    `tfsdk:"scope"`
	BaseURI                        types.String  `tfsdk:"base_uri"`
	FallbackBaseURI                types.String  `tfsdk:"fallback_base_uri"`
	MarketplaceBaseURI             types.String  `tfsdk:"marketplace_base_uri"`
	Demands                        types.List    `tfsdk:"demands"`
	EventCallbacks                 types.Object  `tfsdk:"event_callbacks"`
	Files                          types.List    `tfsdk:"files"`
	Flags                          types.String  `tfsdk:"flags"`
	Language                       types.String  `tfsdk:"language"`
	Licensing                      types.Object  `tfsdk:"licensing"`
	ManifestVersion                types.Float64 `tfsdk:"manifest_version"`
	RestrictedTo                   types.List    `tfsdk:"restricted_to"`
	ServiceInstanceType            types.String  `tfsdk:"service_instance_type"`
	LastPublished                  types.String  `tfsdk:"last_published"`
	RegistrationID                 types.String  `tfsdk:"registration_id"`
	InstallStateLastUpdated        types.String  `tfsdk:"install_state_last_updated"`
	InstallStateInstallationIssues types.List    `tfsdk:"install_state_installation_issues"`
	InstallStateFlags              types.String  `tfsdk:"install_state_flags"`
	LastVersionCheck               types.String  `tfsdk:"last_version_check"`
}

// extensionFlagTokens splits a flags enum string ("builtIn, multiVersion, trusted") into its tokens.
func extensionFlagTokens(flags string) []string {
	tokens := []string{}
	for _, token := range strings.Split(flags, ",") {
		if token = strings.TrimSpace(token); token != "" {
			tokens = append(tokens, token)
		}
	}
	return tokens
}

// extensionIsDisabled reports whether the disabled bit is set in an installState flags string.
func extensionIsDisabled(flags *extensionmanagement.ExtensionStateFlags) bool {
	if flags == nil {
		return false
	}
	for _, token := range extensionFlagTokens(string(*flags)) {
		if strings.EqualFold(token, extensionDisabledFlag) {
			return true
		}
	}
	return false
}

func extensionStringOrNull(value *string) types.String {
	if value == nil {
		return types.StringNull()
	}
	return types.StringValue(*value)
}

func extensionTimeOrNull(value *azuredevops.Time) types.String {
	if value == nil {
		return types.StringNull()
	}
	return types.StringValue(value.Time.UTC().Format(time.RFC3339Nano))
}

func extensionStringList(ctx context.Context, values *[]string) (types.List, diag.Diagnostics) {
	items := []string{}
	if values != nil {
		items = *values
	}
	return types.ListValueFrom(ctx, types.StringType, items)
}

func extensionCallbackURI(callback *extensionmanagement.ExtensionEventCallback) types.String {
	if callback == nil {
		return types.StringNull()
	}
	return extensionStringOrNull(callback.Uri)
}

// newExtensionRead flattens an installed extension, and the time of its last version check taken
// from the extension-states route, into the attributes both the resource and the data source expose.
func newExtensionRead(ctx context.Context, ext *extensionmanagementextras.InstalledExtension, lastVersionCheck *time.Time) (extensionRead, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := extensionRead{
		Disabled:           types.BoolValue(false),
		Version:            extensionStringOrNull(ext.Version),
		ExtensionName:      extensionStringOrNull(ext.ExtensionName),
		PublisherName:      extensionStringOrNull(ext.PublisherName),
		BaseURI:            extensionStringOrNull(ext.BaseUri),
		FallbackBaseURI:    extensionStringOrNull(ext.FallbackBaseUri),
		MarketplaceBaseURI: extensionStringOrNull(ext.MarketplaceBaseUri),
		Language:           extensionStringOrNull(ext.Language),
		LastPublished:      extensionTimeOrNull(ext.LastPublished),
		ManifestVersion:    types.Float64Null(),
		EventCallbacks:     types.ObjectNull(extensionEventCallbacksAttrTypes),
		Licensing:          types.ObjectNull(extensionLicensingAttrTypes),
		LastVersionCheck:   types.StringNull(),
		Flags:              types.StringNull(),
		InstallStateFlags:  types.StringNull(),

		ServiceInstanceType: types.StringNull(),
		RegistrationID:      types.StringNull(),
	}
	if ext.Flags != nil {
		out.Flags = types.StringValue(string(*ext.Flags))
	}
	if ext.ManifestVersion != nil {
		out.ManifestVersion = types.Float64Value(*ext.ManifestVersion)
	}
	if ext.ServiceInstanceType != nil {
		out.ServiceInstanceType = types.StringValue(ext.ServiceInstanceType.String())
	}
	if ext.RegistrationId != nil {
		out.RegistrationID = types.StringValue(ext.RegistrationId.String())
	}
	if lastVersionCheck != nil {
		out.LastVersionCheck = types.StringValue(lastVersionCheck.UTC().Format(time.RFC3339Nano))
	}

	var d diag.Diagnostics
	out.Scope, d = extensionStringList(ctx, ext.Scopes)
	diags.Append(d...)
	out.Demands, d = extensionStringList(ctx, ext.Demands)
	diags.Append(d...)
	out.RestrictedTo, d = extensionStringList(ctx, ext.RestrictedTo)
	diags.Append(d...)

	if ext.EventCallbacks != nil {
		callbacks := extensionEventCallbacksModel{
			PostDisable:   extensionCallbackURI(ext.EventCallbacks.PostDisable),
			PostEnable:    extensionCallbackURI(ext.EventCallbacks.PostEnable),
			PostInstall:   extensionCallbackURI(ext.EventCallbacks.PostInstall),
			PostUninstall: extensionCallbackURI(ext.EventCallbacks.PostUninstall),
			PostUpdate:    extensionCallbackURI(ext.EventCallbacks.PostUpdate),
			PreInstall:    extensionCallbackURI(ext.EventCallbacks.PreInstall),
			VersionCheck:  extensionCallbackURI(ext.EventCallbacks.VersionCheck),
		}
		out.EventCallbacks, d = types.ObjectValueFrom(ctx, extensionEventCallbacksAttrTypes, callbacks)
		diags.Append(d...)
	}

	files := []extensionFileModel{}
	if ext.Files != nil {
		for _, file := range *ext.Files {
			files = append(files, extensionFileModel{
				AssetType: extensionStringOrNull(file.AssetType),
				Source:    extensionStringOrNull(file.Source),
			})
		}
	}
	out.Files, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: extensionFileAttrTypes}, files)
	diags.Append(d...)

	if ext.Licensing != nil {
		overrides := []extensionLicensingOverrideModel{}
		if ext.Licensing.Overrides != nil {
			for _, override := range *ext.Licensing.Overrides {
				item := extensionLicensingOverrideModel{ID: extensionStringOrNull(override.Id), Behavior: types.StringNull()}
				if override.Behavior != nil {
					item.Behavior = types.StringValue(string(*override.Behavior))
				}
				overrides = append(overrides, item)
			}
		}
		overridesList, listDiags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: extensionLicensingOverrideAttrTypes}, overrides)
		diags.Append(listDiags...)
		out.Licensing, d = types.ObjectValueFrom(ctx, extensionLicensingAttrTypes, extensionLicensingModel{Overrides: overridesList})
		diags.Append(d...)
	}

	issues := []extensionInstallIssueModel{}
	if ext.InstallState != nil {
		out.Disabled = types.BoolValue(extensionIsDisabled(ext.InstallState.Flags))
		if ext.InstallState.Flags != nil {
			out.InstallStateFlags = types.StringValue(string(*ext.InstallState.Flags))
		}
		out.InstallStateLastUpdated = extensionTimeOrNull(ext.InstallState.LastUpdated)
		if ext.InstallState.InstallationIssues != nil {
			for _, issue := range *ext.InstallState.InstallationIssues {
				item := extensionInstallIssueModel{
					Message: extensionStringOrNull(issue.Message),
					Source:  extensionStringOrNull(issue.Source),
					Type:    types.StringNull(),
				}
				if issue.Type != nil {
					item.Type = types.StringValue(string(*issue.Type))
				}
				issues = append(issues, item)
			}
		}
	}
	out.InstallStateInstallationIssues, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: extensionInstallIssueAttrTypes}, issues)
	diags.Append(d...)

	return out, diags
}
