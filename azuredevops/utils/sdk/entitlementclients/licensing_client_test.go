//go:build all || entitlementclients

package entitlementclients

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The route templates are the ones the live service publishes (census of the vssps host).
var entitlementClientsLicensingLocations = []entitlementClientsLocation{
	{"6490e566-b299-49a7-a4e4-28749752581f", "Licensing", "Entitlements", "_apis/{area}/{resource}/{userId}", "7.2", 1},
	{"ea37be6f-8cd7-48dd-983d-2b72d6e3da0f", "Licensing", "Entitlements", "_apis/{area}/{resource}", "7.2", 1},
	{"06a191b0-ec2f-4ee2-8c15-3ab15eafe8e6", "Licensing", "Entitlements", "_apis/{area}/{resource}/search", "7.2", 2},
	{"c01e9fd5-0d8c-4d5e-9a68-734bd8da6a38", "Licensing", "Entitlements", "_apis/{area}/{resource}/me", "7.2", 1},
	{"d3266b87-d395-4e91-97a5-0215b81a0b7d", "Licensing", "Usage", "_apis/{area}/{resource}", "7.2", 1},
	{"01bce8d3-c130-480f-a332-474ae3f6662e", "Licensing", "AccountAssignedExtensions", "_apis/{area}/{resource}", "7.2", 1},
	{"5434f182-7f32-4135-8326-9340d887c08a", "Licensing", "ExtensionEntitlements", "_apis/{area}/{resource}/all/{extensionId}", "7.2", 1},
	{"8cec75ea-044f-4245-ab0d-a82dafcc85ea", "Licensing", "ExtensionEntitlements", "_apis/{area}/{resource}/{userId}", "7.2", 1},
}

func newEntitlementClientsLicensingClient(t *testing.T, status int, reply string) (licensing.Client, *entitlementClientsRecorded) {
	t.Helper()
	srv, last := newEntitlementClientsServer(t, entitlementClientsLicensingLocations, status, reply)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &licensing.ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}, last
}

// entitlementClientsDecodeStrict decodes into v and fails on any field the model does not know:
// the SDK models are only worth having if they hold everything the service sends.
func entitlementClientsDecodeStrict(t *testing.T, body string, v interface{}) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader([]byte(body)))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(v))
}

// What GET licensing/entitlements/{userId} returns: license is a string, not an object.
const entitlementClientsAccountEntitlement = `{
 "license":"Account-Express",
 "accountId":"33333333-3333-3333-3333-333333333333",
 "userId":"11111111-1111-1111-1111-111111111111",
 "user":{"displayName":"Fabrikam User","url":"https://example.invalid/u","id":"11111111-1111-1111-1111-111111111111","uniqueName":"u@example.invalid","imageUrl":"https://example.invalid/i","descriptor":"msa.abc"},
 "assignmentSource":"unknown",
 "origin":"none",
 "status":"active",
 "assignmentDate":"2025-01-02T03:04:05Z",
 "lastAccessedDate":"2025-02-03T04:05:06Z",
 "dateCreated":"2025-01-01T00:00:00Z",
 "lastUpdated":"2025-03-04T05:06:07Z",
 "externalLastSyncDate":"2025-04-05T06:07:08Z",
 "rights":{"level":"express","reason":""}
}`

func TestLicensingClient_AccountEntitlementDecodesTheStringLicenseAndTheNewDates(t *testing.T) {
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK, entitlementClientsAccountEntitlement)
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")

	ent, err := c.GetAccountEntitlement(context.Background(), licensing.GetAccountEntitlementArgs{UserId: &id})
	require.NoError(t, err)
	require.NotNil(t, ent.License)
	assert.Equal(t, "Account-Express", *ent.License)
	require.NotNil(t, ent.LastUpdated)
	assert.Equal(t, 2025, ent.LastUpdated.Time.Year())
	require.NotNil(t, ent.ExternalLastSyncDate)
	assert.Equal(t, 4, int(ent.ExternalLastSyncDate.Time.Month()))
	assert.Equal(t, "msa.abc", *ent.User.Descriptor)
	assert.Equal(t, "/_apis/licensing/entitlements/"+id.String(), strings.ToLower(last.path))
	assert.Contains(t, last.accept, "api-version=7.1-preview.1")

	var strict licensing.AccountEntitlement
	entitlementClientsDecodeStrict(t, entitlementClientsAccountEntitlement, &strict)
}

func TestLicensingClient_GetAccountEntitlementNeedsAUserId(t *testing.T) {
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK, `{}`)
	_, err := c.GetAccountEntitlement(context.Background(), licensing.GetAccountEntitlementArgs{})
	assert.Error(t, err)
	assert.Empty(t, last.method)
}

func TestLicensingClient_GetAccountEntitlementsPagesWithTopAndSkip(t *testing.T) {
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK, `{"count":1,"value":[`+entitlementClientsAccountEntitlement+`]}`)
	top, skip := 5, 10

	list, err := c.GetAccountEntitlements(context.Background(), licensing.GetAccountEntitlementsArgs{Top: &top, Skip: &skip})
	require.NoError(t, err)
	require.Len(t, *list, 1)
	assert.Equal(t, "Account-Express", *(*list)[0].License)
	assert.Equal(t, "skip=10&top=5", last.query)
	assert.Equal(t, "/_apis/licensing/entitlements", strings.ToLower(last.path))
}

func TestLicensingClient_GetMyAccountEntitlementUsesTheMeRoute(t *testing.T) {
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK, entitlementClientsAccountEntitlement)

	ent, err := c.GetMyAccountEntitlement(context.Background(), licensing.GetMyAccountEntitlementArgs{})
	require.NoError(t, err)
	assert.Equal(t, "Account-Express", *ent.License)
	assert.Equal(t, "/_apis/licensing/entitlements/me", strings.ToLower(last.path))
}

func TestLicensingClient_SearchAccountEntitlementsReturnsTheContinuationToken(t *testing.T) {
	const page = `{"continuationToken":"more","accountEntitlements":[` + entitlementClientsAccountEntitlement + `]}`
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK, page)
	token, filter := "tok", "name eq 'contoso'"

	res, err := c.SearchAccountEntitlements(context.Background(), licensing.SearchAccountEntitlementsArgs{ContinuationToken: &token, Filter: &filter})
	require.NoError(t, err)
	assert.Equal(t, "more", *res.ContinuationToken)
	require.Len(t, *res.AccountEntitlements, 1)
	assert.Equal(t, "%24filter=name+eq+%27contoso%27&continuationToken=tok", last.query)
	assert.Equal(t, "/_apis/licensing/entitlements/search", strings.ToLower(last.path))

	var strict licensing.AccountEntitlementSearchResult
	entitlementClientsDecodeStrict(t, page, &strict)
}

func TestLicensingClient_UsageDecodesTheNumericLicense(t *testing.T) {
	const row = `{"license":{"license":2,"source":"account"},"provisionedCount":5,"usedCount":3,"msdnExpiredCount":1,"disabledCount":2,"pendingProvisionedCount":4}`
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK, `{"count":1,"value":[`+row+`]}`)

	usage, err := c.GetAccountLicensesUsage(context.Background(), licensing.GetAccountLicensesUsageArgs{})
	require.NoError(t, err)
	require.Len(t, *usage, 1)
	u := (*usage)[0]
	assert.Equal(t, 2, *u.License.License)
	assert.Equal(t, licensing.LicensingSourceValues.Account, *u.License.Source)
	assert.Equal(t, []int{5, 3, 1, 2, 4}, []int{*u.ProvisionedCount, *u.UsedCount, *u.MsdnExpiredCount, *u.DisabledCount, *u.PendingProvisionedCount})
	assert.Equal(t, "/_apis/licensing/usage", strings.ToLower(last.path))

	var strict licensing.AccountLicenseUsage
	entitlementClientsDecodeStrict(t, row, &strict)
}

func TestLicensingClient_AccountAssignedExtensions(t *testing.T) {
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK, `{"count":1,"value":[{"extensionGalleryId":"ms.feed","licensingSource":"account","assignmentSource":"unknown"}]}`)

	ext, err := c.GetAccountAssignedExtensions(context.Background(), licensing.GetAccountAssignedExtensionsArgs{})
	require.NoError(t, err)
	require.Len(t, *ext, 1)
	assert.Equal(t, "ms.feed", *(*ext)[0].ExtensionGalleryId)
	assert.Equal(t, "/_apis/licensing/accountassignedextensions", strings.ToLower(last.path))
}

func TestLicensingClient_ExtensionStatusForUsersDecodesTheUserMap(t *testing.T) {
	const body = `{"count":2,"value":{"11111111-1111-1111-1111-111111111111":{"assignmentStatus":"notAssigned","sourceCollectionName":null},"22222222-2222-2222-2222-222222222222":{"assignmentStatus":"assigned","sourceCollectionName":"Fabrikam"}}}`
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK, body)
	ext := "ms.vss-code-search"

	status, err := c.GetExtensionStatusForUsers(context.Background(), licensing.GetExtensionStatusForUsersArgs{ExtensionId: &ext})
	require.NoError(t, err)
	require.Len(t, *status, 2)
	assigned := (*status)["22222222-2222-2222-2222-222222222222"]
	assert.Equal(t, "assigned", *assigned.AssignmentStatus)
	assert.Equal(t, "Fabrikam", *assigned.SourceCollectionName)
	assert.Nil(t, (*status)["11111111-1111-1111-1111-111111111111"].SourceCollectionName)
	assert.Equal(t, "/_apis/licensing/extensionentitlements/all/ms.vss-code-search", strings.ToLower(last.path))

	_, err = c.GetExtensionStatusForUsers(context.Background(), licensing.GetExtensionStatusForUsersArgs{})
	assert.Error(t, err)
}

func TestLicensingClient_ExtensionsAssignedToUserKeepsEveryEntry(t *testing.T) {
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK, `{"count":1,"value":{"ms.feed":"account"}}`)
	id := uuid.New()

	ext, err := c.GetExtensionsAssignedToUser(context.Background(), licensing.GetExtensionsAssignedToUserArgs{UserId: &id})
	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"ms.feed": "account"}, *ext)
	assert.Equal(t, "/_apis/licensing/extensionentitlements/"+id.String(), strings.ToLower(last.path))

	empty, _ := newEntitlementClientsLicensingClient(t, http.StatusOK, `{"count":0,"value":{}}`)
	none, err := empty.GetExtensionsAssignedToUser(context.Background(), licensing.GetExtensionsAssignedToUserArgs{UserId: &id})
	require.NoError(t, err)
	assert.Empty(t, *none)

	_, err = c.GetExtensionsAssignedToUser(context.Background(), licensing.GetExtensionsAssignedToUserArgs{})
	assert.Error(t, err)
}

func TestLicensingClient_ServiceErrorIsReturnedNotSwallowed(t *testing.T) {
	c, _ := newEntitlementClientsLicensingClient(t, http.StatusNotFound, `{"message":"no such user","typeKey":"EntitlementNotFoundException"}`)
	id := uuid.New()

	_, err := c.GetAccountEntitlement(context.Background(), licensing.GetAccountEntitlementArgs{UserId: &id})
	require.Error(t, err)
	var wrapped azuredevops.WrappedError
	require.ErrorAs(t, err, &wrapped)
	assert.Equal(t, http.StatusNotFound, *wrapped.StatusCode)
}

func TestLicensingClient_AssignExtensionToUsersSendsThePutBody(t *testing.T) {
	c, last := newEntitlementClientsLicensingClient(t, http.StatusOK,
		`{"count":1,"value":[{"accountId":"33333333-3333-3333-3333-333333333333","extensionId":"fabrikam.tool","message":"","operation":"assign","result":"success","userId":"11111111-1111-1111-1111-111111111111"}]}`)
	user := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	ext := "fabrikam.tool"
	source := licensing.LicensingSourceValues.Account
	auto := false

	res, err := c.AssignExtensionToUsers(context.Background(), licensing.AssignExtensionToUsersArgs{Body: &licensing.ExtensionAssignment{
		ExtensionGalleryId: &ext, UserIds: &[]uuid.UUID{user}, LicensingSource: &source, IsAutoAssignment: &auto,
	}})
	require.NoError(t, err)
	require.Len(t, *res, 1)
	assert.Equal(t, "success", *(*res)[0].Result)
	assert.Equal(t, user, *(*res)[0].UserId)

	assert.Equal(t, http.MethodPut, last.method)
	assert.Equal(t, "/_apis/licensing/extensionentitlements", strings.TrimSuffix(strings.ToLower(last.path), "/"))
	var sent map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(last.body), &sent))
	assert.Equal(t, "fabrikam.tool", sent["extensionGalleryId"])
	assert.Equal(t, "account", sent["licensingSource"])
	assert.Equal(t, false, sent["isAutoAssignment"])
	assert.Equal(t, []interface{}{user.String()}, sent["userIds"])

	_, err = c.AssignExtensionToUsers(context.Background(), licensing.AssignExtensionToUsersArgs{})
	assert.Error(t, err)
}

func TestLicensingClient_RevokeExtensionFromUsersSendsTheDelete(t *testing.T) {
	user := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	ext := "fabrikam.tool"

	c, last := newEntitlementClientsLicensingClient(t, http.StatusNoContent, ``)
	res, err := c.RevokeExtensionFromUsers(context.Background(), licensing.RevokeExtensionFromUsersArgs{ExtensionId: &ext, UserIds: &[]uuid.UUID{user}})
	require.NoError(t, err)
	assert.Empty(t, *res)
	assert.Equal(t, http.MethodDelete, last.method)
	assert.Equal(t, "/_apis/licensing/extensionentitlements", strings.TrimSuffix(strings.ToLower(last.path), "/"))
	assert.Contains(t, last.query, "extensionId=fabrikam.tool")
	assert.Contains(t, last.query, "userIds="+user.String())

	withBody, _ := newEntitlementClientsLicensingClient(t, http.StatusOK,
		`{"count":1,"value":[{"extensionId":"fabrikam.tool","operation":"revoke","result":"error","message":"not assigned","userId":"11111111-1111-1111-1111-111111111111"}]}`)
	res, err = withBody.RevokeExtensionFromUsers(context.Background(), licensing.RevokeExtensionFromUsersArgs{ExtensionId: &ext, UserIds: &[]uuid.UUID{user}})
	require.NoError(t, err)
	require.Len(t, *res, 1)
	assert.Equal(t, "not assigned", *(*res)[0].Message)

	_, err = c.RevokeExtensionFromUsers(context.Background(), licensing.RevokeExtensionFromUsersArgs{UserIds: &[]uuid.UUID{user}})
	assert.Error(t, err)
	_, err = c.RevokeExtensionFromUsers(context.Background(), licensing.RevokeExtensionFromUsersArgs{ExtensionId: &ext})
	assert.Error(t, err)
}
