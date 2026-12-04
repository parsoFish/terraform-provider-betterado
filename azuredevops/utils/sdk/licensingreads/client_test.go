//go:build all || licensingreads

package licensingreads

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const licensingReadsLocationsBody = `{"count":4,"value":[
{"id":"6490e566-b299-49a7-a4e4-28749752581f","area":"Licensing","resourceName":"Entitlements","routeTemplate":"_apis/{area}/{resource}/{userId}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"ea37be6f-8cd7-48dd-983d-2b72d6e3da0f","area":"Licensing","resourceName":"Entitlements","routeTemplate":"_apis/{area}/{resource}","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"06a191b0-ec2f-4ee2-8c15-3ab15eafe8e6","area":"Licensing","resourceName":"Entitlements","routeTemplate":"_apis/{area}/{resource}/search","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"},
{"id":"c01e9fd5-0d8c-4d5e-9a68-734bd8da6a38","area":"Licensing","resourceName":"Entitlements","routeTemplate":"_apis/{area}/{resource}/me","resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"}]}`

const licensingReadsEntitlementBody = `{"license":"Account-Express","accountId":"11111111-1111-1111-1111-111111111111","userId":"22222222-2222-2222-2222-222222222222","user":{"displayName":"Jane Doe","url":"https://example.invalid/self","id":"22222222-2222-2222-2222-222222222222","uniqueName":"jane@fabrikam.example","imageUrl":"https://example.invalid/avatar","descriptor":"aad.abc"},"assignmentSource":"unknown","origin":"none","status":"active","assignmentDate":"2024-06-19T08:45:14.4587724+00:00","lastAccessedDate":"2026-12-04T15:07:20.82178+00:00","dateCreated":"2024-06-19T08:45:13.9900224+00:00","lastUpdated":"2024-06-19T08:45:14.4587724+00:00","externalLastSyncDate":"0001-01-01T00:00:00+00:00","rights":{"level":"express","reason":""}}`

// licensingReadsTestClient serves the fixture routes and records every GET url.
// licensingReadsWrite writes a fixture body, failing the test when the write fails.
func licensingReadsWrite(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("writing the fixture response: %v", err)
	}
}

func licensingReadsTestClient(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			licensingReadsWrite(t, w, licensingReadsLocationsBody)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}
}

func TestLicensingReads_GetAccountEntitlement(t *testing.T) {
	var gotPath string
	c := licensingReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		licensingReadsWrite(t, w, licensingReadsEntitlementBody)
	})
	id := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	got, err := c.GetAccountEntitlement(context.Background(), GetAccountEntitlementArgs{UserId: &id})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Licensing/Entitlements/22222222-2222-2222-2222-222222222222", gotPath)
	require.NotNil(t, got.License)
	assert.Equal(t, "Account-Express", *got.License)
	assert.Equal(t, id, *got.UserId)
	assert.Equal(t, "jane@fabrikam.example", *got.User.UniqueName)
	assert.Equal(t, "express", *got.Rights.Level)
	assert.Equal(t, "0001-01-01T00:00:00+00:00", *got.ExternalLastSyncDate)
}

func TestLicensingReads_GetAccountEntitlementRequiresUserId(t *testing.T) {
	c := licensingReadsTestClient(t, func(http.ResponseWriter, *http.Request) { t.Fatal("no request expected") })
	_, err := c.GetAccountEntitlement(context.Background(), GetAccountEntitlementArgs{})
	require.Error(t, err)
}

func TestLicensingReads_GetMyAccountEntitlement(t *testing.T) {
	var gotPath string
	c := licensingReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		licensingReadsWrite(t, w, licensingReadsEntitlementBody)
	})
	got, err := c.GetMyAccountEntitlement(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Licensing/Entitlements/me", gotPath)
	assert.Equal(t, "Account-Express", *got.License)
}

func TestLicensingReads_ListAccountEntitlementsSendsPaging(t *testing.T) {
	var gotPath, gotQuery string
	c := licensingReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.Query().Encode()
		licensingReadsWrite(t, w, `{"count":2,"value":[`+licensingReadsEntitlementBody+`,`+licensingReadsEntitlementBody+`]}`)
	})
	top, skip := 2, 4
	got, err := c.ListAccountEntitlements(context.Background(), ListAccountEntitlementsArgs{Top: &top, Skip: &skip})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Licensing/Entitlements", gotPath)
	assert.Contains(t, gotQuery, "top=2")
	assert.Contains(t, gotQuery, "skip=4")
	assert.Len(t, *got, 2)
}

func TestLicensingReads_SearchAccountEntitlementsSendsFilterAndToken(t *testing.T) {
	var gotPath string
	var gotQuery map[string][]string
	c := licensingReadsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.Query()
		licensingReadsWrite(t, w, `{"continuationToken":"next","accountEntitlements":[`+licensingReadsEntitlementBody+`]}`)
	})
	filter, token := "name eq 'jane'", "tok"
	got, err := c.SearchAccountEntitlements(context.Background(), SearchAccountEntitlementsArgs{Filter: &filter, ContinuationToken: &token})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/Licensing/Entitlements/search", gotPath)
	assert.Equal(t, []string{"name eq 'jane'"}, gotQuery["$filter"])
	assert.Equal(t, []string{"tok"}, gotQuery["continuationToken"])
	require.NotNil(t, got.ContinuationToken)
	assert.Equal(t, "next", *got.ContinuationToken)
	assert.Len(t, *got.AccountEntitlements, 1)
}

func TestLicensingReads_ErrorStatusIsReturned(t *testing.T) {
	c := licensingReadsTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		licensingReadsWrite(t, w, `{"message":"Invalid filter"}`)
	})
	_, err := c.SearchAccountEntitlements(context.Background(), SearchAccountEntitlementsArgs{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Invalid filter")
}
