//go:build all || data_extension_scopes

package extensionmanagement

import (
	"context"
	"net/http"
	"testing"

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

func TestExtensionScopesDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewExtensionScopesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_extension_scopes", resp.TypeName)
}

func TestExtensionScopesDataSource_Configure(t *testing.T) {
	extensionReadsTestConfigure(t, NewExtensionScopesDataSource().(datasource.DataSourceWithConfigure))
}

func extensionScopesTestScopes() *[]extensionmanagement.Scope {
	return &[]extensionmanagement.Scope{
		{Value: converter.String("vso.build"), Title: converter.String("Build (read)"), Description: converter.String("Grants read access to builds.")},
		{Value: converter.String("vso.release")},
	}
}

func extensionScopesTestAssert(t *testing.T, out extensionScopesDataModel) {
	t.Helper()
	require.Len(t, out.Scopes, 2)
	assert.Equal(t, "vso.build", out.Scopes[0].Value.ValueString())
	assert.Equal(t, "Build (read)", out.Scopes[0].Title.ValueString())
	assert.Equal(t, "Grants read access to builds.", out.Scopes[0].Description.ValueString())
	assert.Equal(t, "vso.release", out.Scopes[1].Value.ValueString())
	assert.True(t, out.Scopes[1].Title.IsNull())
}

func TestExtensionScopesDataSource_Read_ByID(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockExtensionmgmtreadsClient(ctrl)
	clients := &client.AggregatedClient{ExtensionMgmtReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().
		GetExtensionScopes(clients.Ctx, extensionmgmtreads.GetExtensionScopesArgs{ExtensionId: converter.String("aws-vsts-tools")}).
		Return(extensionScopesTestScopes(), nil).
		Times(1)

	var out extensionScopesDataModel
	resp := extensionReadsTestRead(t, NewExtensionScopesDataSource(), clients, &extensionScopesDataModel{
		ExtensionID: types.StringValue("aws-vsts-tools"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, "aws-vsts-tools", out.ID.ValueString())
	extensionScopesTestAssert(t, out)
}

func TestExtensionScopesDataSource_Read_ByName(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockExtensionmgmtreadsClient(ctrl)
	clients := &client.AggregatedClient{ExtensionMgmtReadsClient: reads, Ctx: context.Background()}
	reads.EXPECT().
		GetExtensionScopesByName(clients.Ctx, extensionmgmtreads.GetExtensionScopesByNameArgs{
			PublisherName: converter.String("AmazonWebServices"),
			ExtensionName: converter.String("aws-vsts-tools"),
			Version:       converter.String("1.27.0"),
		}).
		Return(extensionScopesTestScopes(), nil).
		Times(1)

	var out extensionScopesDataModel
	resp := extensionReadsTestRead(t, NewExtensionScopesDataSource(), clients, &extensionScopesDataModel{
		PublisherName: types.StringValue("AmazonWebServices"),
		ExtensionName: types.StringValue("aws-vsts-tools"),
		Version:       types.StringValue("1.27.0"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(t, "AmazonWebServices/aws-vsts-tools/1.27.0", out.ID.ValueString())
	extensionScopesTestAssert(t, out)
}

func TestExtensionScopesDataSource_Read_NotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockExtensionmgmtreadsClient(ctrl)
	clients := &client.AggregatedClient{ExtensionMgmtReadsClient: reads, Ctx: context.Background()}
	status := http.StatusNotFound
	reads.EXPECT().
		GetExtensionScopes(clients.Ctx, gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: &status, Message: converter.String("gone")}).
		Times(1)

	resp := extensionReadsTestRead(t, NewExtensionScopesDataSource(), clients, &extensionScopesDataModel{
		ExtensionID: types.StringValue("missing"),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Extension not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestExtensionScopesDataSource_Read_APIError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	reads := azdosdkmocks.NewMockExtensionmgmtreadsClient(ctrl)
	clients := &client.AggregatedClient{ExtensionMgmtReadsClient: reads, Ctx: context.Background()}
	status := http.StatusUnauthorized
	reads.EXPECT().
		GetExtensionScopesByName(clients.Ctx, gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: &status, Message: converter.String("denied")}).
		Times(1)

	resp := extensionReadsTestRead(t, NewExtensionScopesDataSource(), clients, &extensionScopesDataModel{
		PublisherName: types.StringValue("p"),
		ExtensionName: types.StringValue("e"),
		Version:       types.StringValue("1"),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading extension scopes", resp.Diagnostics.Errors()[0].Summary(),
		"an error other than 404 must not be reported as not found")
}

// TestExtensionScopesDataSource_ConfigValidators holds the accepted and rejected
// ways of selecting the extension.
func TestExtensionScopesDataSource_ConfigValidators(t *testing.T) {
	str := types.StringValue
	cases := []struct {
		name    string
		input   extensionScopesDataModel
		wantErr bool
	}{
		{"by id", extensionScopesDataModel{ExtensionID: str("e")}, false},
		{"by name", extensionScopesDataModel{PublisherName: str("p"), ExtensionName: str("e"), Version: str("1")}, false},
		{"neither", extensionScopesDataModel{}, true},
		{"id and publisher", extensionScopesDataModel{ExtensionID: str("e"), PublisherName: str("p"), ExtensionName: str("e"), Version: str("1")}, true},
		{"publisher alone", extensionScopesDataModel{PublisherName: str("p")}, true},
		{"publisher without version", extensionScopesDataModel{PublisherName: str("p"), ExtensionName: str("e")}, true},
		{"id with version", extensionScopesDataModel{ExtensionID: str("e"), Version: str("1")}, true},
		{"name without publisher", extensionScopesDataModel{ExtensionName: str("e"), Version: str("1")}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ds := NewExtensionScopesDataSource()
			config := extensionReadsTestConfig(t, ds, &tc.input)
			var diags []string
			for _, v := range ds.(datasource.DataSourceWithConfigValidators).ConfigValidators(context.Background()) {
				var resp datasource.ValidateConfigResponse
				v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: config}, &resp)
				for _, d := range resp.Diagnostics.Errors() {
					diags = append(diags, d.Summary())
				}
			}
			if tc.wantErr {
				assert.NotEmpty(t, diags, "config must be rejected")
			} else {
				assert.Empty(t, diags, "config must be accepted")
			}
		})
	}
}
