//go:build all || data_extensions

package extensionmanagement

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/gallery"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestExtensionsDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewExtensionsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_extensions", resp.TypeName)
}

func TestExtensionsDataSource_Configure(t *testing.T) {
	extensionReadsTestConfigure(t, NewExtensionsDataSource().(datasource.DataSourceWithConfigure))
}

func TestExtensionsDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mgmt := azdosdkmocks.NewMockExtensionmanagementClient(ctrl)
	clients := &client.AggregatedClient{ExtensionManagementClient: mgmt, Ctx: context.Background()}

	registration := uuid.MustParse("dbbdff5f-f89f-42af-a59d-eb94d26677da")
	instance := uuid.MustParse("00000000-0000-8888-8000-000000000000")
	published := time.Date(2026, 11, 23, 19, 16, 37, 20000000, time.UTC)
	flags := extensionmanagement.ExtensionStateFlags("disabled")
	extFlags := extensionmanagement.ExtensionFlags("builtIn, trusted")
	issueType := extensionmanagement.InstalledExtensionStateIssueTypeValues.Error
	mgmt.EXPECT().
		GetInstalledExtensions(clients.Ctx, extensionmanagement.GetInstalledExtensionsArgs{
			IncludeDisabledExtensions: converter.Bool(true),
			IncludeErrors:             converter.Bool(true),
			AssetTypes:                &[]string{"Microsoft.VisualStudio.Services.Icons.Default", "*"},
			IncludeInstallationIssues: converter.Bool(false),
		}).
		Return(&[]extensionmanagement.InstalledExtension{
			{
				ExtensionId:         converter.String("aws-vsts-tools"),
				ExtensionName:       converter.String("AWS Toolkit for Azure DevOps"),
				PublisherId:         converter.String("AmazonWebServices"),
				PublisherName:       converter.String("Amazon Web Services"),
				Version:             converter.String("1.27.0"),
				RegistrationId:      &registration,
				ManifestVersion:     converter.ToPtr(1.0),
				BaseUri:             converter.String("https://example.invalid/base"),
				FallbackBaseUri:     converter.String("https://example.invalid/fallback"),
				Language:            converter.String("en-US"),
				ServiceInstanceType: &instance,
				Flags:               &extFlags,
				LastPublished:       &azuredevops.Time{Time: published},
				Scopes:              &[]string{"vso.build", "vso.release"},
				Demands:             &[]string{"api-version/3.0"},
				InstallState: &extensionmanagement.InstalledExtensionState{
					Flags:       &flags,
					LastUpdated: &azuredevops.Time{Time: published},
					InstallationIssues: &[]extensionmanagement.InstalledExtensionStateIssue{
						{Message: converter.String("bad"), Source: converter.String("Demands"), Type: &issueType},
					},
				},
				Files: &[]gallery.ExtensionFile{
					{AssetType: converter.String("Icons.Default"), Language: converter.String("en"), Source: converter.String("img/icon.png")},
				},
			},
			{
				ExtensionId: converter.String("feed"),
				Version:     converter.String("20.282.0.1"),
			},
		}, nil).
		Times(1)

	var out extensionsDataModel
	resp := extensionReadsTestRead(t, NewExtensionsDataSource(), clients, &extensionsDataModel{
		IncludeDisabled:           types.BoolValue(true),
		IncludeErrors:             types.BoolValue(true),
		IncludeInstallationIssues: types.BoolValue(false),
		AssetTypes:                []types.String{types.StringValue("Microsoft.VisualStudio.Services.Icons.Default"), types.StringValue("*")},
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "extensions", out.ID.ValueString())
	require.Len(t, out.Extensions, 2)
	first := out.Extensions[0]
	assert.Equal(t, "aws-vsts-tools", first.ExtensionID.ValueString())
	assert.Equal(t, "AWS Toolkit for Azure DevOps", first.ExtensionName.ValueString())
	assert.Equal(t, "AmazonWebServices", first.PublisherID.ValueString())
	assert.Equal(t, "Amazon Web Services", first.PublisherName.ValueString())
	assert.Equal(t, "1.27.0", first.Version.ValueString())
	assert.Equal(t, registration.String(), first.RegistrationID.ValueString())
	assert.InDelta(t, 1.0, first.ManifestVersion.ValueFloat64(), 0)
	assert.Equal(t, "https://example.invalid/base", first.BaseURI.ValueString())
	assert.Equal(t, "https://example.invalid/fallback", first.FallbackBaseURI.ValueString())
	assert.Equal(t, "en-US", first.Language.ValueString())
	assert.Equal(t, instance.String(), first.ServiceInstanceType.ValueString())
	assert.Equal(t, "builtIn, trusted", first.Flags.ValueString())
	assert.Equal(t, "2026-11-23T19:16:37.02Z", first.LastPublished.ValueString())
	assert.Equal(t, []types.String{types.StringValue("vso.build"), types.StringValue("vso.release")}, first.Scopes)
	assert.Equal(t, []types.String{types.StringValue("api-version/3.0")}, first.Demands)
	assert.Empty(t, first.RestrictedTo)
	require.NotNil(t, first.InstallState)
	assert.Equal(t, "disabled", first.InstallState.Flags.ValueString())
	assert.Equal(t, "2026-11-23T19:16:37.02Z", first.InstallState.LastUpdated.ValueString())
	require.Len(t, first.InstallState.InstallationIssues, 1)
	assert.Equal(t, "bad", first.InstallState.InstallationIssues[0].Message.ValueString())
	assert.Equal(t, "error", first.InstallState.InstallationIssues[0].Type.ValueString())
	require.Len(t, first.Files, 1)
	assert.Equal(t, "Icons.Default", first.Files[0].AssetType.ValueString())
	assert.Equal(t, "en", first.Files[0].Language.ValueString())
	assert.Equal(t, "img/icon.png", first.Files[0].Source.ValueString())

	second := out.Extensions[1]
	assert.Equal(t, "feed", second.ExtensionID.ValueString())
	assert.True(t, second.RegistrationID.IsNull())
	assert.True(t, second.Flags.IsNull())
	assert.Nil(t, second.InstallState, "absent install state is null")
	assert.Empty(t, second.Scopes)
	assert.Empty(t, second.Files)
}

func TestExtensionsDataSource_Read_NoFilters(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mgmt := azdosdkmocks.NewMockExtensionmanagementClient(ctrl)
	clients := &client.AggregatedClient{ExtensionManagementClient: mgmt, Ctx: context.Background()}
	mgmt.EXPECT().GetInstalledExtensions(clients.Ctx, extensionmanagement.GetInstalledExtensionsArgs{}).Return(nil, nil).Times(1)

	var out extensionsDataModel
	resp := extensionReadsTestRead(t, NewExtensionsDataSource(), clients, &extensionsDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, "extensions", out.ID.ValueString())
	assert.NotNil(t, out.Extensions)
	assert.Empty(t, out.Extensions)
}

func TestExtensionsDataSource_Read_APIError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mgmt := azdosdkmocks.NewMockExtensionmanagementClient(ctrl)
	clients := &client.AggregatedClient{ExtensionManagementClient: mgmt, Ctx: context.Background()}
	mgmt.EXPECT().GetInstalledExtensions(clients.Ctx, gomock.Any()).Return(nil, errors.New("boom")).Times(1)

	resp := extensionReadsTestRead(t, NewExtensionsDataSource(), clients, &extensionsDataModel{}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
