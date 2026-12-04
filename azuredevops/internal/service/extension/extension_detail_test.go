//go:build all || extension

package extension

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/gallery"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmanagementextras"
	"github.com/stretchr/testify/require"
)

func TestExtensionIsDisabled(t *testing.T) {
	flags := func(value string) *extensionmanagement.ExtensionStateFlags {
		f := extensionmanagement.ExtensionStateFlags(value)
		return &f
	}
	for name, tc := range map[string]struct {
		flags    *extensionmanagement.ExtensionStateFlags
		disabled bool
	}{
		"nil":                    {nil, false},
		"none":                   {flags("none"), false},
		"disabled alone":         {flags("disabled"), true},
		"disabled among others":  {flags("builtIn, disabled, trusted"), true},
		"disabled after a comma": {flags("none, disabled"), true},
		"other flags only":       {flags("builtIn, multiVersion, trusted"), false},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.disabled, extensionIsDisabled(tc.flags))
		})
	}
}

func extensionTestInstalled() *extensionmanagementextras.InstalledExtension {
	registration := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	instance := uuid.MustParse("00000036-0000-8888-8000-000000000000")
	published := azuredevops.Time{Time: time.Date(2026, 11, 16, 20, 5, 48, 273000000, time.UTC)}
	updated := azuredevops.Time{Time: time.Date(2026, 12, 4, 2, 0, 2, 523000000, time.UTC)}
	stateFlags := extensionmanagement.ExtensionStateFlags("disabled, trusted")
	extFlags := extensionmanagement.ExtensionFlags("builtIn, trusted")
	behavior := extensionmanagement.ContributionLicensingBehaviorType("includeIfLicensed")
	issueType := extensionmanagement.InstalledExtensionStateIssueType("warning")
	return &extensionmanagementextras.InstalledExtension{
		InstalledExtension: extensionmanagement.InstalledExtension{
			ExtensionId:     converter.String("feed"),
			PublisherId:     converter.String("ms"),
			ExtensionName:   converter.String("Package Management"),
			PublisherName:   converter.String("Microsoft"),
			Version:         converter.String("1.2.3"),
			BaseUri:         converter.String("https://cdn.example/base"),
			FallbackBaseUri: converter.String("https://fallback.example/base"),
			Language:        converter.String("en-US"),
			ManifestVersion: converter.ToPtr(1.0),
			Flags:           &extFlags,
			Scopes:          &[]string{"vso.work"},
			Demands:         &[]string{"api-version/3.0"},
			RestrictedTo:    &[]string{"member"},
			EventCallbacks: &extensionmanagement.ExtensionEventCallbackCollection{
				PreInstall:   &extensionmanagement.ExtensionEventCallback{Uri: converter.String("https://cb.example/pre")},
				VersionCheck: &extensionmanagement.ExtensionEventCallback{Uri: converter.String("https://cb.example/check")},
			},
			Files: &[]gallery.ExtensionFile{
				{AssetType: converter.String("Icons.Default"), Source: converter.String("https://cdn.example/icon")},
			},
			Licensing: &extensionmanagement.ExtensionLicensing{
				Overrides: &[]extensionmanagement.LicensingOverride{{Id: converter.String("ms.contribution"), Behavior: &behavior}},
			},
			InstallState: &extensionmanagement.InstalledExtensionState{
				Flags:       &stateFlags,
				LastUpdated: &updated,
				InstallationIssues: &[]extensionmanagement.InstalledExtensionStateIssue{
					{Message: converter.String("demand missing"), Source: converter.String("Demands"), Type: &issueType},
				},
			},
			LastPublished:       &published,
			RegistrationId:      &registration,
			ServiceInstanceType: &instance,
		},
		MarketplaceBaseUri: converter.String("https://market.example/base"),
	}
}

func TestNewExtensionRead_flattensEveryField(t *testing.T) {
	ctx := context.Background()
	checked := time.Date(2026, 11, 24, 2, 0, 4, 937000000, time.UTC)

	read, diags := newExtensionRead(ctx, extensionTestInstalled(), &checked)
	require.False(t, diags.HasError(), "%v", diags)

	require.Equal(t, "https://cdn.example/base", read.BaseURI.ValueString())
	require.Equal(t, "https://fallback.example/base", read.FallbackBaseURI.ValueString())
	require.Equal(t, "https://market.example/base", read.MarketplaceBaseURI.ValueString())
	require.Equal(t, "en-US", read.Language.ValueString())
	require.Equal(t, 1.0, read.ManifestVersion.ValueFloat64())
	require.Equal(t, "builtIn, trusted", read.Flags.ValueString())
	require.Equal(t, "11111111-2222-3333-4444-555555555555", read.RegistrationID.ValueString())
	require.Equal(t, "00000036-0000-8888-8000-000000000000", read.ServiceInstanceType.ValueString())
	require.Equal(t, "2026-11-16T20:05:48.273Z", read.LastPublished.ValueString())
	require.Equal(t, "2026-12-04T02:00:02.523Z", read.InstallStateLastUpdated.ValueString())
	require.Equal(t, "2026-11-24T02:00:04.937Z", read.LastVersionCheck.ValueString())
	require.Equal(t, "disabled, trusted", read.InstallStateFlags.ValueString())
	require.True(t, read.Disabled.ValueBool(), "the disabled token of the state flags must still set disabled")

	var scope, demands, restricted []string
	require.False(t, read.Scope.ElementsAs(ctx, &scope, false).HasError())
	require.False(t, read.Demands.ElementsAs(ctx, &demands, false).HasError())
	require.False(t, read.RestrictedTo.ElementsAs(ctx, &restricted, false).HasError())
	require.Equal(t, []string{"vso.work"}, scope)
	require.Equal(t, []string{"api-version/3.0"}, demands)
	require.Equal(t, []string{"member"}, restricted)

	var callbacks extensionEventCallbacksModel
	require.False(t, read.EventCallbacks.As(ctx, &callbacks, basicObjectOptions()).HasError())
	require.Equal(t, "https://cb.example/pre", callbacks.PreInstall.ValueString())
	require.Equal(t, "https://cb.example/check", callbacks.VersionCheck.ValueString())
	require.True(t, callbacks.PostInstall.IsNull(), "a callback the extension does not declare is null")

	var files []extensionFileModel
	require.False(t, read.Files.ElementsAs(ctx, &files, false).HasError())
	require.Len(t, files, 1)
	require.Equal(t, "Icons.Default", files[0].AssetType.ValueString())
	require.Equal(t, "https://cdn.example/icon", files[0].Source.ValueString())

	var licensing extensionLicensingModel
	require.False(t, read.Licensing.As(ctx, &licensing, basicObjectOptions()).HasError())
	var overrides []extensionLicensingOverrideModel
	require.False(t, licensing.Overrides.ElementsAs(ctx, &overrides, false).HasError())
	require.Len(t, overrides, 1)
	require.Equal(t, "ms.contribution", overrides[0].ID.ValueString())
	require.Equal(t, "includeIfLicensed", overrides[0].Behavior.ValueString())

	var issues []extensionInstallIssueModel
	require.False(t, read.InstallStateInstallationIssues.ElementsAs(ctx, &issues, false).HasError())
	require.Len(t, issues, 1)
	require.Equal(t, "demand missing", issues[0].Message.ValueString())
	require.Equal(t, "Demands", issues[0].Source.ValueString())
	require.Equal(t, "warning", issues[0].Type.ValueString())
}

func TestNewExtensionRead_emptyObjectIsKnown(t *testing.T) {
	ctx := context.Background()
	ext := &extensionmanagementextras.InstalledExtension{
		InstalledExtension: extensionmanagement.InstalledExtension{ExtensionId: converter.String("feed"), PublisherId: converter.String("ms")},
	}

	read, diags := newExtensionRead(ctx, ext, nil)
	require.False(t, diags.HasError(), "%v", diags)

	for name, list := range map[string]types.List{
		"scope": read.Scope, "demands": read.Demands, "restricted_to": read.RestrictedTo,
		"files": read.Files, "install_state_installation_issues": read.InstallStateInstallationIssues,
	} {
		require.False(t, list.IsNull() || list.IsUnknown(), "%s must be a known empty list, not null", name)
		require.Empty(t, list.Elements(), name)
	}
	require.False(t, read.Disabled.ValueBool())
	require.False(t, read.Disabled.IsNull(), "disabled is always known")
	require.True(t, read.EventCallbacks.IsNull())
	require.True(t, read.Licensing.IsNull())
	require.True(t, read.LastVersionCheck.IsNull())
	require.True(t, read.MarketplaceBaseURI.IsNull())
	require.True(t, read.ManifestVersion.IsNull())
}

func TestExtensionLastVersionCheck_matchesByIdsIgnoringCase(t *testing.T) {
	checked := azuredevops.Time{Time: time.Date(2026, 11, 24, 2, 0, 4, 0, time.UTC)}
	other := azuredevops.Time{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	states := []extensionmanagement.ExtensionState{
		{PublisherName: converter.String("ms"), ExtensionName: converter.String("azure-artifacts"), LastVersionCheck: &other},
		{PublisherName: converter.String("MS"), ExtensionName: converter.String("Feed"), LastVersionCheck: &checked},
		{PublisherName: converter.String("ms"), ExtensionName: converter.String("no-check")},
	}

	got := extensionLastVersionCheck(&states, "ms", "feed")
	require.NotNil(t, got)
	require.Equal(t, checked.Time, *got)
	require.Nil(t, extensionLastVersionCheck(&states, "ms", "no-check"))
	require.Nil(t, extensionLastVersionCheck(&states, "ms", "unknown"))
	require.Nil(t, extensionLastVersionCheck(nil, "ms", "feed"))
}

// The embedded read struct must line up with the schema: setting a flattened model into state
// fails when a tfsdk tag and a schema attribute differ.
func TestExtensionModels_matchTheirSchemas(t *testing.T) {
	ctx := context.Background()
	read, diags := newExtensionRead(ctx, extensionTestInstalled(), nil)
	require.False(t, diags.HasError(), "%v", diags)

	resourceSchema := resource.SchemaResponse{}
	NewExtensionResource().Schema(ctx, resource.SchemaRequest{}, &resourceSchema)
	require.False(t, resourceSchema.Diagnostics.HasError())
	require.False(t, resourceSchema.Schema.ValidateImplementation(ctx).HasError())
	state := tfsdk.State{Schema: resourceSchema.Schema}
	require.False(t, state.Set(ctx, &extensionModel{
		ID: types.StringValue("ms/feed"), ExtensionID: types.StringValue("feed"), PublisherID: types.StringValue("ms"),
		UninstallReason: types.StringNull(), UninstallReasonCode: types.StringNull(), extensionRead: read,
	}).HasError())

	dataSchema := datasource.SchemaResponse{}
	NewExtensionDataSource().Schema(ctx, datasource.SchemaRequest{}, &dataSchema)
	require.False(t, dataSchema.Diagnostics.HasError())
	require.False(t, dataSchema.Schema.ValidateImplementation(ctx).HasError())
	dataState := tfsdk.State{Schema: dataSchema.Schema}
	require.False(t, dataState.Set(ctx, &extensionDataModel{
		ID: types.StringValue("ms/feed"), ExtensionID: types.StringValue("feed"), PublisherID: types.StringValue("ms"),
		extensionRead: read,
	}).HasError())

	for _, name := range []string{
		"base_uri", "fallback_base_uri", "marketplace_base_uri", "demands", "event_callbacks", "files", "flags",
		"language", "licensing", "manifest_version", "restricted_to", "service_instance_type", "last_published",
		"registration_id", "install_state_last_updated", "install_state_installation_issues", "install_state_flags",
		"last_version_check",
	} {
		require.True(t, resourceSchema.Schema.Attributes[name].IsComputed(), "resource %s must be computed", name)
		require.False(t, resourceSchema.Schema.Attributes[name].IsOptional(), "resource %s must not be optional", name)
		require.True(t, dataSchema.Schema.Attributes[name].IsComputed(), "data source %s must be computed", name)
	}
	for _, name := range []string{"uninstall_reason", "uninstall_reason_code"} {
		require.True(t, resourceSchema.Schema.Attributes[name].IsOptional(), "%s must be optional", name)
		require.False(t, resourceSchema.Schema.Attributes[name].IsComputed(), "%s is not read back, so not computed", name)
	}
}
