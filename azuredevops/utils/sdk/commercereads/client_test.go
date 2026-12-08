//go:build all || commercereads

package commercereads

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Meters location is served at resource version 2, as on the live service: the client
// negotiates a request down to the version the location serves, so a fixture that stopped at
// version 1 would hide the preview.2 request.
const commerceReadsLocationsBody = `{"count":3,"value":[
{"id":"e8950ce5-80bc-421f-b093-033c18fd3d79","area":"Commerce","resourceName":"OfferSubscription","routeTemplate":"_apis/{area}/{resource}/{resourceName}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"e8135f49-a1dc-4135-80f4-120bbfc2acf0","area":"Commerce","resourceName":"CommercePackage","routeTemplate":"_apis/{area}/{resource}/{resourceName}","resourceVersion":1,"minVersion":"3.0","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"afb09d56-7740-4eb0-867f-792021fab7c9","area":"Commerce","resourceName":"Meters","routeTemplate":"_apis/{area}/{resource}/{resourceName}","resourceVersion":2,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"}]}`

//nolint:misspell // the API spells billingMode "committment"
const commerceReadsMeterJSON = `{"meterId":1,"platformMeterId":"daf52501-330a-4a7a-a88a-cf85ed40988f","galleryId":"ms.vss-vstsuser","name":"StandardLicense","renewalFrequency":"monthly","billingMode":"committment","category":"legacy","offerScope":"account","billingState":"paid","status":"active","unit":"Seat","assignmentModel":"explicit","billingStartDate":"2000-01-01T00:00:00Z","trialDays":0,"previewGraceDays":0,"includedQuantity":5,"currentQuantity":5,"committedQuantity":5,"maximumQuantity":50000,"absoluteMaximumQuantity":2147483647,"trialCycles":0,"autoAssignOnAccess":false,"billingEntity":"selfManaged","minimumRequiredAccessLevel":"express","includedInLicenseLevel":"none","fixedQuantityPlans":null,"isFirstParty":true}`

// commerceReadsWrite writes a fixture body, failing the test when the write fails.
func commerceReadsWrite(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("writing the fixture response: %v", err)
	}
}

func commerceReadsTestClient(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			commerceReadsWrite(t, w, commerceReadsLocationsBody)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}
}

func commerceReadsStr(s string) *string { return &s }

func TestCommerceReads_GetCommercePackage(t *testing.T) {
	var gotPath string
	c := commerceReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		commerceReadsWrite(t, w, `{"offerMeters":[`+commerceReadsMeterJSON+`],"offerSubscriptions":[{"offerMeter":`+commerceReadsMeterJSON+`,"renewalGroup":"monthly","committedQuantity":5,"includedQuantity":5,"maximumQuantity":10005,"isUseable":true,"resetDate":"2027-01-01T00:00:00Z","trialExpiryDate":null}],"configuration":{"key":"value"}}`)
	})
	got, err := c.GetCommercePackage(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Commerce/CommercePackage", gotPath)
	require.Len(t, *got.OfferMeters, 1)
	assert.Equal(t, "StandardLicense", *(*got.OfferMeters)[0].Name)
	assert.Equal(t, 50000, *(*got.OfferMeters)[0].MaximumQuantity)
	require.Len(t, *got.OfferSubscriptions, 1)
	assert.Equal(t, 5, *(*got.OfferSubscriptions)[0].CommittedQuantity)
	assert.Equal(t, "value", (*got.Configuration)["key"])
}

func TestCommerceReads_GetMeter(t *testing.T) {
	var gotPath string
	c := commerceReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		commerceReadsWrite(t, w, `{"name":"Build","committedQuantity":0,"disabledResourceActionLink":null,"disabledReason":"none","includedQuantity":1800,"isUseable":true,"isPaidBillingEnabled":false,"maximumQuantity":50000,"resetDate":"2027-01-01T00:00:00Z"}`)
	})
	got, err := c.GetMeter(context.Background(), GetMeterArgs{ResourceName: commerceReadsStr("Build")})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Commerce/Meters/Build", gotPath)
	assert.Equal(t, "Build", *got.Name)
	assert.Equal(t, 1800, *got.IncludedQuantity)
	assert.True(t, *got.IsUseable)
	assert.Equal(t, 2027, got.ResetDate.Time.Year())
}

func TestCommerceReads_ListMeters(t *testing.T) {
	var gotPath string
	c := commerceReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		commerceReadsWrite(t, w, `{"count":1,"value":[`+commerceReadsMeterJSON+`]}`)
	})
	got, err := c.ListMeters(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Commerce/Meters", gotPath)
	require.Len(t, *got, 1)
	assert.Equal(t, "ms.vss-vstsuser", *(*got)[0].GalleryId)
}

func TestCommerceReads_RoutesAreRequestedWithTheirOwnAPIVersion(t *testing.T) {
	var gotAccept string
	c := commerceReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotAccept = r.Header.Get("Accept")
		switch r.URL.Path {
		case "/_apis/Commerce/Meters":
			commerceReadsWrite(t, w, `{"count":0,"value":[]}`)
		default:
			commerceReadsWrite(t, w, `{"name":"Build"}`)
		}
	})
	name := commerceReadsStr("Build")

	// The meters list answers HTTP 500 under 7.1-preview.1 and works under
	// 7.1-preview.2 (the SDK fork's commerce client documents both).
	_, err := c.ListMeters(context.Background())
	require.NoError(t, err)
	assert.Contains(t, gotAccept, "api-version=7.1-preview.2")

	// The named meter and the offer subscription stay on the version they were verified with.
	_, err = c.GetMeter(context.Background(), GetMeterArgs{ResourceName: name})
	require.NoError(t, err)
	assert.Contains(t, gotAccept, "api-version=7.1-preview.1")

	_, err = c.GetOfferSubscription(context.Background(), GetOfferSubscriptionArgs{ResourceName: name})
	require.NoError(t, err)
	assert.Contains(t, gotAccept, "api-version=7.1-preview.1")
}

func TestCommerceReads_GetOfferSubscription(t *testing.T) {
	var gotPath string
	c := commerceReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		commerceReadsWrite(t, w, `{"offerMeter":`+commerceReadsMeterJSON+`,"committedQuantity":3,"includedQuantity":5,"maximumQuantity":9,"trialExpiryDate":"2026-12-31T00:00:00Z"}`)
	})
	got, err := c.GetOfferSubscription(context.Background(), GetOfferSubscriptionArgs{ResourceName: commerceReadsStr("Build")})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Commerce/OfferSubscription/Build", gotPath)
	assert.Equal(t, 3, *got.CommittedQuantity)
	assert.Equal(t, 2026, got.TrialExpiryDate.Time.Year())
}

func TestCommerceReads_ResourceNameIsRequired(t *testing.T) {
	c := commerceReadsTestClient(t, func(http.ResponseWriter, *http.Request) { t.Fatal("no request expected") })
	_, err := c.GetMeter(context.Background(), GetMeterArgs{})
	require.Error(t, err)
	_, err = c.GetOfferSubscription(context.Background(), GetOfferSubscriptionArgs{ResourceName: commerceReadsStr("")})
	require.Error(t, err)
}

func TestCommerceReads_DeprecatedRouteErrorIsReturned(t *testing.T) {
	c := commerceReadsTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		commerceReadsWrite(t, w, `{"message":"Deprecated SPS API"}`)
	})
	_, err := c.GetOfferSubscription(context.Background(), GetOfferSubscriptionArgs{ResourceName: commerceReadsStr("Build")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Deprecated SPS API")
}

func TestCommerceReads_ResourceNameIsEscapedInThePath(t *testing.T) {
	var gotPath string
	c := commerceReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		commerceReadsWrite(t, w, `{"name":"x"}`)
	})
	_, err := c.GetMeter(context.Background(), GetMeterArgs{ResourceName: commerceReadsStr("a/b c")})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Commerce/Meters/a%2Fb%20c", gotPath)
}
