//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func uetestDataSource(t *testing.T) (*UserEntitlementDataSource, datasource.SchemaResponse) {
	t.Helper()
	d := NewUserEntitlementDataSource().(*UserEntitlementDataSource)
	var sr datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	return d, sr
}

func uetestDataConfig(t *testing.T, sr datasource.SchemaResponse, overrides map[string]string) tfsdk.Config {
	t.Helper()
	objType := sr.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range overrides {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	return tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(objType, vals)}
}

func uetestDataRead(t *testing.T, agg *client.AggregatedClient, overrides map[string]string) (*datasource.ReadResponse, userEntitlementModel) {
	t.Helper()
	d, sr := uetestDataSource(t)
	d.client = agg
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: uetestDataConfig(t, sr, overrides)}, resp)
	var got userEntitlementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestUserEntitlementDataSource_SchemaAndMetadata(t *testing.T) {
	d, sr := uetestDataSource(t)
	var meta datasource.MetadataResponse
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	require.Equal(t, "betterado_user_entitlement", meta.TypeName)
	require.False(t, sr.Schema.ValidateImplementation(context.Background()).HasError())

	// Every attribute of the resource is readable from the data source.
	for name := range uetestResourceSchema(t).Attributes {
		_, ok := sr.Schema.Attributes[name]
		require.True(t, ok, "data source exposes %s", name)
	}
	require.True(t, sr.Schema.Attributes["id"].IsOptional())
	require.True(t, sr.Schema.Attributes["principal_name"].IsOptional())

	require.Len(t, d.ConfigValidators(context.Background()), 1)
}

func TestUserEntitlementDataSource_ReadsByID(t *testing.T) {
	agg, mock, _ := uetestAggregated(t)
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Stakeholder, licensing.LicensingSourceValues.Account,
		uetestProject(uetestProjectID, memberentitlementmanagement.GroupTypeValues.ProjectReader, uetestTeamID))
	mock.EXPECT().GetUserEntitlement(gomock.Any(), memberentitlementmanagement.GetUserEntitlementArgs{UserId: &uetestEntitlementID}).Return(api, nil)

	resp, got := uetestDataRead(t, agg, map[string]string{"id": uetestEntitlementID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, uetestEntitlementID.String(), got.ID.ValueString())
	require.Equal(t, "jane.doe@contoso.example", got.PrincipalName.ValueString())
	require.Equal(t, "stakeholder", got.AccountLicenseType.ValueString())
	require.Equal(t, "2026-01-02T03:04:05Z", got.DateCreated.ValueString())
	require.Len(t, got.GroupAssignments.Elements(), 1)
	require.Len(t, uetestProjectsOf(t, got.ProjectEntitlements), 1)
}

func TestUserEntitlementDataSource_ReadsByPrincipalName(t *testing.T) {
	agg, mock, _ := uetestAggregated(t)
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	other := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	otherID := uetestProjectID
	other.Id = &otherID
	other.User.PrincipalName = func() *string { v := "jane.doe@contoso.example.au"; return &v }()

	var filter string
	mock.EXPECT().SearchUserEntitlements(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a memberentitlementmanagement.SearchUserEntitlementsArgs) (*memberentitlementmanagement.PagedGraphMemberList, error) {
			filter = *a.Filter
			// The service's name filter is a substring match: both come back.
			return &memberentitlementmanagement.PagedGraphMemberList{Members: &[]memberentitlementmanagement.UserEntitlement{*other, *api}}, nil
		})
	mock.EXPECT().GetUserEntitlement(gomock.Any(), memberentitlementmanagement.GetUserEntitlementArgs{UserId: &uetestEntitlementID}).Return(api, nil)

	resp, got := uetestDataRead(t, agg, map[string]string{"principal_name": uetestPrincipalName})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, uetestEntitlementID.String(), got.ID.ValueString())
	require.Equal(t, uetestPrincipalName, got.PrincipalName.ValueString(), "the configured spelling is kept")
	require.Equal(t, "name eq 'Jane.Doe@Contoso.example'", filter)
}

func TestUserEntitlementDataSource_FilterEscapesQuotes(t *testing.T) {
	require.Equal(t, "'o''brien@contoso.example'", userEntitlementFilterLiteral("o'brien@contoso.example"))
}

func TestUserEntitlementDataSource_LookupFailures(t *testing.T) {
	// No match.
	agg, mock, _ := uetestAggregated(t)
	mock.EXPECT().SearchUserEntitlements(gomock.Any(), gomock.Any()).Return(&memberentitlementmanagement.PagedGraphMemberList{}, nil)
	resp, _ := uetestDataRead(t, agg, map[string]string{"principal_name": uetestPrincipalName})
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no user entitlement")

	// Two exact matches.
	agg, mock, _ = uetestAggregated(t)
	a := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	mock.EXPECT().SearchUserEntitlements(gomock.Any(), gomock.Any()).
		Return(&memberentitlementmanagement.PagedGraphMemberList{Members: &[]memberentitlementmanagement.UserEntitlement{*a, *a}}, nil)
	resp, _ = uetestDataRead(t, agg, map[string]string{"principal_name": uetestPrincipalName})
	require.True(t, resp.Diagnostics.HasError())

	// Search error.
	agg, mock, _ = uetestAggregated(t)
	mock.EXPECT().SearchUserEntitlements(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
	resp, _ = uetestDataRead(t, agg, map[string]string{"principal_name": uetestPrincipalName})
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503")

	// Neither id nor principal_name.
	agg, _, _ = uetestAggregated(t)
	resp, _ = uetestDataRead(t, agg, map[string]string{})
	require.True(t, resp.Diagnostics.HasError())

	// Bad id.
	agg, _, _ = uetestAggregated(t)
	resp, _ = uetestDataRead(t, agg, map[string]string{"id": "nope"})
	require.True(t, resp.Diagnostics.HasError())
}

func TestUserEntitlementDataSource_MissingOrDeletedEntitlementIsAnError(t *testing.T) {
	agg, mock, _ := uetestAggregated(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, uetestNotFound())
	resp, _ := uetestDataRead(t, agg, map[string]string{"id": uetestEntitlementID.String()})
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "User entitlement not found", resp.Diagnostics.Errors()[0].Summary())

	agg, mock, _ = uetestAggregated(t)
	deleted := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	status := accounts.AccountUserStatusValues.Deleted
	deleted.AccessLevel.Status = &status
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(deleted, nil)
	resp, _ = uetestDataRead(t, agg, map[string]string{"id": uetestEntitlementID.String()})
	require.True(t, resp.Diagnostics.HasError())

	agg, mock, _ = uetestAggregated(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
	resp, _ = uetestDataRead(t, agg, map[string]string{"id": uetestEntitlementID.String()})
	require.True(t, resp.Diagnostics.HasError())
	require.NotEqual(t, "User entitlement not found", resp.Diagnostics.Errors()[0].Summary())
}
