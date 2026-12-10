//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// memberentitlement-142
func TestUserEntitlementAccount_FlattenMapsTheLicensingFields(t *testing.T) {
	obj, diags := flattenUserEntitlementAccount(uetestAccountEntitlement())
	require.False(t, diags.HasError(), "%v", diags)
	attrs := obj.Attributes()
	require.Equal(t, types.StringValue("express"), attrs["rights_level"])
	require.Equal(t, types.StringValue(""), attrs["rights_reason"], "an empty reason is a value, not null")
	require.Equal(t, types.StringValue("none"), attrs["origin"])
	require.Equal(t, types.StringValue("2024-06-19T08:45:14Z"), attrs["assignment_date"])
	require.Equal(t, types.StringValue("2024-06-20T01:02:03Z"), attrs["last_updated"])
	require.True(t, attrs["external_last_sync_date"].(types.String).IsNull(), "the service's zero time means never synchronised")
}

func TestUserEntitlementAccount_FlattenToleratesMissingParts(t *testing.T) {
	obj, diags := flattenUserEntitlementAccount(nil)
	require.False(t, diags.HasError())
	require.True(t, obj.IsNull())

	obj, diags = flattenUserEntitlementAccount(&licensing.AccountEntitlement{})
	require.False(t, diags.HasError(), "%v", diags)
	require.False(t, obj.IsNull())
	for name, v := range obj.Attributes() {
		require.True(t, v.(types.String).IsNull(), "%s is null when the service omits it", name)
	}
}

func TestUserEntitlementAccount_FetchOutcomes(t *testing.T) {
	agg, _, _ := uetestAggregated(t)
	obj, diags := userEntitlementAccountFetch(context.Background(), agg, uetestEntitlementID)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, "express", obj.Attributes()["rights_level"].(types.String).ValueString())
	require.Equal(t, []string{uetestEntitlementID.String()}, uetestRequested(uetestLicensingOf(t, agg)))

	// The licensing service not knowing the user is a null object, not an error.
	agg, _, _ = uetestAggregated(t)
	uetestLicensingOf(t, agg).entitlement, uetestLicensingOf(t, agg).err = nil, uetestNotFound()
	obj, diags = userEntitlementAccountFetch(context.Background(), agg, uetestEntitlementID)
	require.False(t, diags.HasError(), "%v", diags)
	require.True(t, obj.IsNull())

	// Any other failure is reported and never turned into an empty value.
	agg, _, _ = uetestAggregated(t)
	uetestLicensingOf(t, agg).entitlement, uetestLicensingOf(t, agg).err = nil, errors.New("503 upstream")
	_, diags = userEntitlementAccountFetch(context.Background(), agg, uetestEntitlementID)
	require.True(t, diags.HasError())
	require.Contains(t, diags.Errors()[0].Detail(), "503 upstream")

	// A provider without the licensing client says so.
	_, diags = userEntitlementAccountFetch(context.Background(), &client.AggregatedClient{}, uetestEntitlementID)
	require.True(t, diags.HasError())
}

func uetestRequested(l *uetestLicensing) []string {
	out := make([]string, 0, len(l.requested))
	for _, id := range l.requested {
		out = append(out, id.String())
	}
	return out
}

// memberentitlement-035
func TestUserEntitlementFlatten_GitHubLicenseType(t *testing.T) {
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	require.Equal(t, "none", uetestFlatten(t, uetestNullModel(), api).GitHubLicenseType.ValueString())

	enterprise := licensing.GitHubLicenseTypeValues.Enterprise
	api.AccessLevel.GitHubLicenseType = &enterprise
	require.Equal(t, "enterprise", uetestFlatten(t, uetestNullModel(), api).GitHubLicenseType.ValueString())

	api.AccessLevel.GitHubLicenseType = nil
	require.True(t, uetestFlatten(t, uetestNullModel(), api).GitHubLicenseType.IsNull())
}

func TestUserEntitlementSchema_GitHubLicenseTypeAndAccountEntitlementAreReadOnly(t *testing.T) {
	s := uetestResourceSchema(t)
	for _, name := range []string{"github_license_type", "account_entitlement"} {
		a, ok := s.Attributes[name]
		require.True(t, ok, name)
		require.True(t, a.IsComputed(), name)
		require.False(t, a.IsOptional(), name)
		require.False(t, a.IsRequired(), name)
	}
}

func TestUserEntitlementResource_ReadCarriesTheLicensingView(t *testing.T) {
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	state := uetestStoredModel(t, api, uetestPlanModel("express", "account"))

	r, mock := uetestMockedResource(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(api, nil)
	resp, got := uetestRead(t, r, state)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "express", got.AccountEntitlement.Attributes()["rights_level"].(types.String).ValueString())
	require.Equal(t, "none", got.GitHubLicenseType.ValueString())
	require.Equal(t, []string{uetestEntitlementID.String()}, uetestRequested(uetestLicensingOf(t, r.client)))

	// A failing licensing read fails the refresh and keeps the resource.
	r, mock = uetestMockedResource(t)
	uetestLicensingOf(t, r.client).entitlement, uetestLicensingOf(t, r.client).err = nil, errors.New("503 upstream")
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(api, nil)
	resp, _ = uetestRead(t, r, state)
	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull())
}

func TestUserEntitlementResource_CreateAndImportCarryTheLicensingView(t *testing.T) {
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)

	r, mock := uetestMockedResource(t)
	mock.EXPECT().AddUserEntitlement(gomock.Any(), gomock.Any()).Return(uetestPostResponse(api), nil)
	resp, got := uetestCreate(t, r, uetestPlanModel("express", "account"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, got.AccountEntitlement.IsNull())
	require.False(t, got.AccountEntitlement.IsUnknown(), "no unknown value survives the apply")

	r, mock = uetestMockedResource(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(api, nil)
	iresp, imported := uetestImport(t, r, uetestEntitlementID.String())
	require.False(t, iresp.Diagnostics.HasError(), "%v", iresp.Diagnostics)
	require.Equal(t, "express", imported.AccountEntitlement.Attributes()["rights_level"].(types.String).ValueString())
}

func TestUserEntitlementResource_UpdateRefreshesTheLicensingView(t *testing.T) {
	old := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	updated := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Stakeholder, licensing.LicensingSourceValues.Account)
	state := uetestStoredModel(t, old, uetestNullModel())
	plan := state
	plan.AccountLicenseType = types.StringValue("stakeholder")
	plan.MsdnLicenseType = types.StringUnknown()
	plan.AccountEntitlement = types.ObjectUnknown(userEntitlementAccountAttrTypes)

	r, mock := uetestMockedResource(t)
	level := licensing.VisualStudioOnlineServiceLevelValues.None
	changed := uetestAccountEntitlement()
	changed.Rights.Level = &level
	uetestLicensingOf(t, r.client).entitlement = changed
	mock.EXPECT().UpdateUserEntitlement(gomock.Any(), gomock.Any()).Return(uetestPatchResponse(updated), nil)
	resp, got := uetestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, got.AccountEntitlement.IsUnknown(), "no unknown value survives the apply")
	require.Equal(t, "none", got.AccountEntitlement.Attributes()["rights_level"].(types.String).ValueString())
}

// memberentitlement-009
func TestUserEntitlementDataSource_ReadsByDescriptor(t *testing.T) {
	agg, mock, _ := uetestAggregated(t)
	api := uetestAPIEntitlement(licensing.AccountLicenseTypeValues.Express, licensing.LicensingSourceValues.Account)
	descriptor := "aad.jane"
	mock.EXPECT().GetUserEntitlement(gomock.Any(), memberentitlementmanagement.GetUserEntitlementArgs{UserDescriptor: &descriptor}).Return(api, nil)

	resp, got := uetestDataRead(t, agg, map[string]string{"descriptor": descriptor})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, uetestEntitlementID.String(), got.ID.ValueString())
	require.Equal(t, descriptor, got.Descriptor.ValueString())
	require.Equal(t, "jane.doe@contoso.example", got.PrincipalName.ValueString())
	require.Equal(t, "express", got.AccountEntitlement.Attributes()["rights_level"].(types.String).ValueString())
	require.Equal(t, "none", got.GitHubLicenseType.ValueString())
}

func TestUserEntitlementDataSource_DescriptorLookupFailures(t *testing.T) {
	agg, mock, _ := uetestAggregated(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, uetestNotFound())
	resp, _ := uetestDataRead(t, agg, map[string]string{"descriptor": "aad.nobody"})
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "User entitlement not found", resp.Diagnostics.Errors()[0].Summary())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "aad.nobody")

	agg, mock, _ = uetestAggregated(t)
	mock.EXPECT().GetUserEntitlement(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
	resp, _ = uetestDataRead(t, agg, map[string]string{"descriptor": "aad.jane"})
	require.True(t, resp.Diagnostics.HasError())
	require.NotEqual(t, "User entitlement not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestUserEntitlementDataSource_DescriptorIsALookupKey(t *testing.T) {
	d, sr := uetestDataSource(t)
	a := sr.Schema.Attributes["descriptor"]
	require.True(t, a.IsOptional())
	require.True(t, a.IsComputed())
	require.Len(t, d.ConfigValidators(context.Background()), 1)
}
