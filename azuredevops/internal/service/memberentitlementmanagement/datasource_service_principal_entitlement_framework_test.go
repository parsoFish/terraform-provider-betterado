//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func speTestRunDataSource(t *testing.T, d *ServicePrincipalEntitlementDataSource, id types.String) (*datasource.ReadResponse, servicePrincipalEntitlementModel) {
	t.Helper()
	ctx := context.Background()
	var sResp datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	typ := sResp.Schema.Type().TerraformType(ctx)

	m := speTestNullModel()
	m.ID = id
	cfgState := tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}
	require.False(t, cfgState.Set(ctx, &m).HasError())

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: cfgState.Raw}}, resp)
	var got servicePrincipalEntitlementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &got).HasError())
	}
	return resp, got
}

func TestServicePrincipalEntitlementDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewServicePrincipalEntitlementDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	require.Equal(t, "betterado_service_principal_entitlement", resp.TypeName)
}

func TestServicePrincipalEntitlementDataSource_ReadsByID(t *testing.T) {
	r, mock := speTestMockedResource(t)
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.EarlyAdopter, licensing.LicensingSourceValues.Account,
		speTestProject(speTestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectAdministrator, speTestTeamID))
	gitHub := licensing.GitHubLicenseTypeValues.Enterprise
	api.AccessLevel.GitHubLicenseType = &gitHub
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a memberentitlementmanagement.GetServicePrincipalEntitlementArgs) (*memberentitlementmanagement.ServicePrincipalEntitlement, error) {
			require.Equal(t, speTestEntitlementID, *a.ServicePrincipalId)
			return api, nil
		})

	d := &ServicePrincipalEntitlementDataSource{client: r.client}
	resp, got := speTestRunDataSource(t, d, types.StringValue(speTestEntitlementID.String()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, speTestEntitlementID.String(), got.ID.ValueString())
	require.Equal(t, speTestOriginID, got.OriginID.ValueString())
	require.Equal(t, "aad", got.Origin.ValueString())
	require.Equal(t, "earlyAdopter", got.AccountLicenseType.ValueString())
	require.Equal(t, "account", got.LicensingSource.ValueString())
	require.Equal(t, "Fabrikam Deploy", got.DisplayName.ValueString())
	require.Equal(t, "fabrikam-deploy", got.PrincipalName.ValueString())
	require.Equal(t, "enterprise", got.GitHubLicenseType.ValueString())
	require.Equal(t, "2026-01-02T03:04:05Z", got.DateCreated.ValueString())
	projects := speTestProjectsOf(t, got.ProjectEntitlements)
	require.Len(t, projects, 1)
	require.Equal(t, "projectAdministrator", projects[0].GroupType.ValueString())
	require.Len(t, got.GroupAssignments.Elements(), 1)
}

func TestServicePrincipalEntitlementDataSource_ReportsDeletedInOrigin(t *testing.T) {
	r, mock := speTestMockedResource(t)
	api := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	api.ServicePrincipal.IsDeletedInOrigin = converter.Bool(true)
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(api, nil)

	d := &ServicePrincipalEntitlementDataSource{client: r.client}
	resp, got := speTestRunDataSource(t, d, types.StringValue(speTestEntitlementID.String()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, got.IsDeletedInOrigin.IsNull())
	require.True(t, got.IsDeletedInOrigin.ValueBool())
	require.Equal(t, speTestEntitlementID.String(), got.ID.ValueString())
}

func TestServicePrincipalEntitlementDataSource_NotFoundAndErrors(t *testing.T) {
	r, mock := speTestMockedResource(t)
	d := &ServicePrincipalEntitlementDataSource{client: r.client}

	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, speTestNotFound())
	resp, _ := speTestRunDataSource(t, d, types.StringValue(speTestEntitlementID.String()))
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Service principal entitlement not found", resp.Diagnostics.Errors()[0].Summary())

	deleted := speTestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	status := accounts.AccountUserStatusValues.Deleted
	deleted.AccessLevel.Status = &status
	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(deleted, nil)
	resp, _ = speTestRunDataSource(t, d, types.StringValue(speTestEntitlementID.String()))
	require.Equal(t, "Service principal entitlement not found", resp.Diagnostics.Errors()[0].Summary())

	mock.EXPECT().GetServicePrincipalEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
	resp, _ = speTestRunDataSource(t, d, types.StringValue(speTestEntitlementID.String()))
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Error reading service principal entitlement", resp.Diagnostics.Errors()[0].Summary())

	resp, _ = speTestRunDataSource(t, d, types.StringValue("not-a-uuid"))
	require.True(t, resp.Diagnostics.HasError())
}

func TestServicePrincipalEntitlementDataSource_UnconfiguredProvider(t *testing.T) {
	resp, _ := speTestRunDataSource(t, &ServicePrincipalEntitlementDataSource{}, types.StringValue(speTestEntitlementID.String()))
	require.True(t, resp.Diagnostics.HasError())
}

func TestServicePrincipalEntitlementDataSource_ConfigureRejectsWrongProviderData(t *testing.T) {
	d := &ServicePrincipalEntitlementDataSource{}
	resp := &datasource.ConfigureResponse{}
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "wrong"}, resp)
	require.True(t, resp.Diagnostics.HasError())

	resp = &datasource.ConfigureResponse{}
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, resp)
	require.False(t, resp.Diagnostics.HasError())
	require.NotNil(t, d.client)
}
