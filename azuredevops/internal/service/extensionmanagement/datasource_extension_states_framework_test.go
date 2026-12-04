//go:build all || data_extension_states

package extensionmanagement

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtreads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestExtensionStatesDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewExtensionStatesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_extension_states", resp.TypeName)
}

func TestExtensionStatesDataSource_Configure(t *testing.T) {
	extensionReadsTestConfigure(t, NewExtensionStatesDataSource().(datasource.DataSourceWithConfigure))
}

func TestExtensionStatesDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockExtensionmgmtreadsClient(ctrl)
	clients := &client.AggregatedClient{ExtensionMgmtReadsClient: reads, Ctx: context.Background()}

	checked := time.Date(2026, 11, 24, 2, 0, 4, 937000000, time.UTC)
	updated := time.Date(2026, 11, 24, 2, 0, 4, 940000000, time.UTC)
	issueType := extensionmanagement.InstalledExtensionStateIssueTypeValues.Warning
	reads.EXPECT().
		GetExtensionStates(clients.Ctx, extensionmgmtreads.GetExtensionStatesArgs{
			IncludeDisabled:           converter.Bool(false),
			IncludeInstallationIssues: converter.Bool(true),
		}).
		Return(&[]extensionmanagement.ExtensionState{
			{
				PublisherName:    converter.String("AmazonWebServices"),
				ExtensionName:    converter.String("aws-vsts-tools"),
				Version:          converter.String("1.27.0"),
				Flags:            converter.ToPtr(extensionmanagement.ExtensionStateFlags("none")),
				LastUpdated:      &azuredevops.Time{Time: updated},
				LastVersionCheck: &azuredevops.Time{Time: checked},
				InstallationIssues: &[]extensionmanagement.InstalledExtensionStateIssue{
					{Message: converter.String("demand not met"), Source: converter.String("Demands"), Type: &issueType},
				},
			},
			{
				PublisherName: converter.String("ms"),
				ExtensionName: converter.String("feed"),
				Flags:         converter.ToPtr(extensionmanagement.ExtensionStateFlags("builtIn, multiVersion, trusted")),
			},
		}, nil).
		Times(1)

	var out extensionStatesDataModel
	resp := extensionReadsTestRead(t, NewExtensionStatesDataSource(), clients, &extensionStatesDataModel{
		IncludeDisabled:           types.BoolValue(false),
		IncludeInstallationIssues: types.BoolValue(true),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "extension-states", out.ID.ValueString())
	require.Len(t, out.States, 2)
	first := out.States[0]
	assert.Equal(t, "AmazonWebServices", first.PublisherName.ValueString())
	assert.Equal(t, "aws-vsts-tools", first.ExtensionName.ValueString())
	assert.Equal(t, "1.27.0", first.Version.ValueString())
	assert.Equal(t, "none", first.Flags.ValueString())
	assert.Equal(t, "2026-11-24T02:00:04.94Z", first.LastUpdated.ValueString())
	assert.Equal(t, "2026-11-24T02:00:04.937Z", first.LastVersionCheck.ValueString())
	require.Len(t, first.InstallationIssues, 1)
	assert.Equal(t, "demand not met", first.InstallationIssues[0].Message.ValueString())
	assert.Equal(t, "Demands", first.InstallationIssues[0].Source.ValueString())
	assert.Equal(t, "warning", first.InstallationIssues[0].Type.ValueString())

	second := out.States[1]
	assert.Equal(t, "builtIn, multiVersion, trusted", second.Flags.ValueString())
	assert.True(t, second.Version.IsNull())
	assert.True(t, second.LastUpdated.IsNull(), "an absent timestamp is null")
	assert.Empty(t, second.InstallationIssues, "absent issues are an empty list")
}

func TestExtensionStatesDataSource_Read_Empty(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockExtensionmgmtreadsClient(ctrl)
	clients := &client.AggregatedClient{ExtensionMgmtReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetExtensionStates(clients.Ctx, extensionmgmtreads.GetExtensionStatesArgs{}).Return(nil, nil).Times(1)

	var out extensionStatesDataModel
	resp := extensionReadsTestRead(t, NewExtensionStatesDataSource(), clients, &extensionStatesDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, "extension-states", out.ID.ValueString())
	assert.NotNil(t, out.States)
	assert.Empty(t, out.States)
}

func TestExtensionStatesDataSource_Read_APIError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockExtensionmgmtreadsClient(ctrl)
	clients := &client.AggregatedClient{ExtensionMgmtReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().GetExtensionStates(clients.Ctx, gomock.Any()).Return(nil, errors.New("boom")).Times(1)

	resp := extensionReadsTestRead(t, NewExtensionStatesDataSource(), clients, &extensionStatesDataModel{}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
