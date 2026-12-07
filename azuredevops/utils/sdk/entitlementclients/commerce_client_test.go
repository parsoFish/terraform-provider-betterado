//go:build all || entitlementclients

package entitlementclients

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/commerce"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var entitlementClientsCommerceLocations = []entitlementClientsLocation{
	{"e8135f49-a1dc-4135-80f4-120bbfc2acf0", "Commerce", "CommercePackage", "_apis/{area}/{resource}/{resourceName}", "7.2", 1},
	{"afb09d56-7740-4eb0-867f-792021fab7c9", "Commerce", "Meters", "_apis/{area}/{resource}/{resourceName}", "7.2", 2},
	{"e8950ce5-80bc-421f-b093-033c18fd3d79", "Commerce", "OfferSubscription", "_apis/{area}/{resource}/{resourceName}", "7.2", 1},
}

func newEntitlementClientsCommerceClient(t *testing.T, status int, reply string) (commerce.Client, *entitlementClientsRecorded) {
	t.Helper()
	srv, last := newEntitlementClientsServer(t, entitlementClientsCommerceLocations, status, reply)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &commerce.ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}, last
}

func jsonMarshalEntitlementClients(v interface{}) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

// What GET commerce/commercepackage returns, trimmed to one meter and one subscription.
const entitlementClientsCommercePackage = `{
 "offerMeters":[{"meterId":1,"platformMeterId":"33333333-3333-3333-3333-333333333333","galleryId":"ms.vss-vstsuser","name":"StandardLicense","renewalFrequency":"monthly","billingMode":"committment","category":"legacy","offerScope":"account","billingState":"paid","status":"active","includedQuantity":5,"maximumQuantity":50000,"absoluteMaximumQuantity":50000,"currentQuantity":0,"committedQuantity":5,"autoAssignOnAccess":true,"assignmentModel":"implicit","billingEntity":"selfManaged","isFirstParty":true,"fixedQuantityPlans":null,"includedInLicenseLevel":"none","minimumRequiredAccessLevel":"express","trialDays":0,"trialCycles":0,"previewGraceDays":0,"unit":"user"}],
 "offerSubscriptions":[{"autoAssignOnAccess":true,"azureSubscriptionId":"00000000-0000-0000-0000-000000000000","azureSubscriptionName":null,"azureSubscriptionState":"unknown","committedQuantity":5,"disabledReason":"none","disabledResourceActionLink":null,"includedQuantity":5,"isPaidBillingEnabled":false,"isPreview":false,"isPurchaseCanceled":false,"isPurchasedDuringTrial":false,"isTrialOrPreview":false,"isUseable":true,"maximumQuantity":50000,"offerMeter":{"meterId":1,"name":"StandardLicense"},"offerSubscriptionId":"44444444-4444-4444-4444-444444444444","renewalGroup":"monthly","resetDate":"2027-01-01T00:00:00Z","startDate":"2025-01-01T00:00:00Z","trialExpiryDate":null}],
 "configuration":{"Upd-Reg-AccountId":"33333333-3333-3333-3333-333333333333"}
}`

func TestCommerceClient_GetCommercePackageDecodesMetersSubscriptionsAndConfiguration(t *testing.T) {
	c, last := newEntitlementClientsCommerceClient(t, http.StatusOK, entitlementClientsCommercePackage)

	pkg, err := c.GetCommercePackage(context.Background(), commerce.GetCommercePackageArgs{})
	require.NoError(t, err)
	require.Len(t, *pkg.OfferMeters, 1)
	meter := (*pkg.OfferMeters)[0]
	assert.Equal(t, "StandardLicense", *meter.Name)
	assert.Equal(t, 5, *meter.IncludedQuantity)
	require.Len(t, *pkg.OfferSubscriptions, 1)
	assert.Equal(t, 5, *(*pkg.OfferSubscriptions)[0].CommittedQuantity)
	assert.Equal(t, "33333333-3333-3333-3333-333333333333", (*pkg.Configuration)["Upd-Reg-AccountId"])
	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/_apis/commerce/commercepackage", strings.ToLower(last.path))
	assert.Contains(t, last.accept, "api-version=7.1-preview.1")

	var strict commerce.ICommercePackage
	entitlementClientsDecodeStrict(t, entitlementClientsCommercePackage, &strict)
}

const entitlementClientsMeter = `{"name":"build","committedQuantity":0,"disabledResourceActionLink":null,"disabledReason":"none","includedQuantity":1800,"isUseable":true,"isPaidBillingEnabled":false,"maximumQuantity":50000,"resetDate":"2027-01-01T00:00:00Z"}`

func TestCommerceClient_GetMetersListsEveryMeterUnderPreview2(t *testing.T) {
	c, last := newEntitlementClientsCommerceClient(t, http.StatusOK, `{"count":1,"value":[`+entitlementClientsMeter+`]}`)

	meters, err := c.GetMeters(context.Background(), commerce.GetMetersArgs{})
	require.NoError(t, err)
	require.Len(t, *meters, 1)
	assert.Equal(t, commerce.ResourceNameValues.Build, *(*meters)[0].Name)
	assert.Equal(t, 1800, *(*meters)[0].IncludedQuantity)
	assert.Equal(t, "/_apis/commerce/meters", strings.ToLower(last.path))
	assert.Contains(t, last.accept, "api-version=7.1-preview.2")

	var strict commerce.ISubscriptionResource
	entitlementClientsDecodeStrict(t, entitlementClientsMeter, &strict)
}

func TestCommerceClient_GetMeterReadsOneMeterByName(t *testing.T) {
	c, last := newEntitlementClientsCommerceClient(t, http.StatusOK, entitlementClientsMeter)
	name := commerce.ResourceNameValues.Build

	meter, err := c.GetMeter(context.Background(), commerce.GetMeterArgs{ResourceName: &name})
	require.NoError(t, err)
	assert.True(t, *meter.IsUseable)
	assert.Equal(t, "/_apis/commerce/meters/build", strings.ToLower(last.path))
	assert.Contains(t, last.accept, "api-version=7.1-preview.2")

	_, err = c.GetMeter(context.Background(), commerce.GetMeterArgs{})
	assert.Error(t, err)
}

func TestCommerceClient_GetOfferSubscriptionReadsOneOfferByName(t *testing.T) {
	c, last := newEntitlementClientsCommerceClient(t, http.StatusOK, `{"committedQuantity":5,"isUseable":true}`)
	name := commerce.ResourceNameValues.StandardLicense

	sub, err := c.GetOfferSubscription(context.Background(), commerce.GetOfferSubscriptionArgs{ResourceName: &name})
	require.NoError(t, err)
	assert.Equal(t, 5, *sub.CommittedQuantity)
	assert.Equal(t, "/_apis/commerce/offersubscription/standardlicense", strings.ToLower(last.path))

	_, err = c.GetOfferSubscription(context.Background(), commerce.GetOfferSubscriptionArgs{})
	assert.Error(t, err)
}

func TestCommerceClient_DeprecatedRouteErrorIsReturned(t *testing.T) {
	c, _ := newEntitlementClientsCommerceClient(t, http.StatusBadRequest, `{"message":"Deprecated SPS API","typeKey":"VssServiceException"}`)
	name := commerce.ResourceNameValues.Build

	_, err := c.GetOfferSubscription(context.Background(), commerce.GetOfferSubscriptionArgs{ResourceName: &name})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Deprecated SPS API")
}
