//go:build all || entitlementclients

package entitlementclients

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The route templates are the ones the live service publishes (census of the vsaex host).
var entitlementClientsMemberLocations = []entitlementClientsLocation{
	{"387f832c-dbf2-4643-88e9-c1aa94dbb737", "MemberEntitlementManagement", "UserEntitlements", "_apis/{resource}/{userDescriptor}", "7.2", 5},
	{"8480c6eb-ce60-47e9-88df-eca3c801638b", "MemberEntitlementManagement", "UserEntitlements", "_apis/{resource}/{userId}", "7.2", 5},
	{"2280bffa-58a2-49da-822e-0764a1bb44f7", "MemberEntitlementManagement", "GroupEntitlements", "_apis/{resource}/{groupId}", "7.2", 1},
	{"9bce1f43-2629-419f-8f6c-7503be58a4f3", "MemberEntitlementManagement", "GroupEntitlements", "_apis/{resource}/{groupDescriptor}", "7.2", 1},
	{"45a36e53-5286-4518-aa72-2d29f7acc5d8", "MemberEntitlementManagement", "Members", "_apis/GroupEntitlements/{groupId}/{resource}/{memberId}", "7.2", 2},
	{"5ae55b13-c9dd-49d1-957e-6e76c152e3d9", "MemberEntitlementManagement", "UserEntitlementSummary", "_apis/{resource}", "7.2", 2},
	{"1e8cabfb-1fda-461e-860f-eeeae54d06bb", "MemberEntitlementManagement", "MemberEntitlements", "_apis/{resource}/{memberId}", "7.2", 3},
}

func newEntitlementClientsMemberClient(t *testing.T, status int, reply string) (memberentitlementmanagement.Client, *entitlementClientsRecorded) {
	t.Helper()
	srv, last := newEntitlementClientsServer(t, entitlementClientsMemberLocations, status, reply)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	c := &memberentitlementmanagement.ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}
	return c, last
}

// A search page as the service sends it: the legacy `members` array and the `items` array carry
// the same entitlements, next to the continuation token and the total.
const entitlementClientsUserPage = `{
 "members":[{"id":"11111111-1111-1111-1111-111111111111","accessLevel":{"licensingSource":"account","accountLicenseType":"express","gitHubLicenseType":"enterprise"}}],
 "continuationToken":"next-page",
 "totalCount":5,
 "items":[{"id":"11111111-1111-1111-1111-111111111111","accessLevel":{"licensingSource":"account","accountLicenseType":"express","gitHubLicenseType":"enterprise"}}]
}`

func TestMemberEntitlementClient_SearchUserEntitlementsReturnsPagingFields(t *testing.T) {
	c, last := newEntitlementClientsMemberClient(t, http.StatusOK, entitlementClientsUserPage)
	token := "abc"

	page, err := c.SearchUserEntitlements(context.Background(), memberentitlementmanagement.SearchUserEntitlementsArgs{ContinuationToken: &token})
	require.NoError(t, err)
	require.NotNil(t, page.ContinuationToken)
	assert.Equal(t, "next-page", *page.ContinuationToken)
	require.NotNil(t, page.TotalCount)
	assert.Equal(t, 5, *page.TotalCount)
	require.NotNil(t, page.Items)
	require.Len(t, *page.Items, 1)
	require.NotNil(t, page.Members)
	require.Len(t, *page.Members, 1)
	assert.Equal(t, "continuationToken=abc", last.query)
	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/_apis/userentitlements", strings.ToLower(last.path))
}

func TestMemberEntitlementClient_GetGroupMembersReturnsPagingFields(t *testing.T) {
	group := uuid.New()
	c, last := newEntitlementClientsMemberClient(t, http.StatusOK, entitlementClientsUserPage)
	max := 50

	page, err := c.GetGroupMembers(context.Background(), memberentitlementmanagement.GetGroupMembersArgs{GroupId: &group, MaxResults: &max})
	require.NoError(t, err)
	assert.Equal(t, "next-page", *page.ContinuationToken)
	assert.Equal(t, 5, *page.TotalCount)
	assert.Len(t, *page.Items, 1)
	assert.Equal(t, "/_apis/groupentitlements/"+group.String()+"/members", strings.ToLower(last.path))
	assert.Equal(t, "maxResults=50", last.query)
}

func TestMemberEntitlementClient_UserAccessLevelCarriesGitHubLicenseType(t *testing.T) {
	c, _ := newEntitlementClientsMemberClient(t, http.StatusOK, `{"id":"11111111-1111-1111-1111-111111111111","accessLevel":{"licensingSource":"account","accountLicenseType":"express","gitHubLicenseType":"enterprise"}}`)
	id := uuid.New()

	user, err := c.GetUserEntitlement(context.Background(), memberentitlementmanagement.GetUserEntitlementArgs{UserId: &id})
	require.NoError(t, err)
	require.NotNil(t, user.AccessLevel.GitHubLicenseType)
	assert.Equal(t, licensing.GitHubLicenseTypeValues.Enterprise, *user.AccessLevel.GitHubLicenseType)
}

func TestMemberEntitlementClient_AccessLevelRoundTripsGitHubLicenseType(t *testing.T) {
	gh := licensing.GitHubLicenseTypeValues.None
	src := licensing.LicensingSourceValues.GitHub
	level := licensing.AccessLevel{GitHubLicenseType: &gh, LicensingSource: &src}

	c, last := newEntitlementClientsMemberClient(t, http.StatusOK, `{"isSuccess":true}`)
	_, err := c.AddUserEntitlement(context.Background(), memberentitlementmanagement.AddUserEntitlementArgs{
		UserEntitlement: &memberentitlementmanagement.UserEntitlement{AccessLevel: &level},
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"accessLevel":{"gitHubLicenseType":"none","licensingSource":"gitHub"}}`, last.body)
}

func TestMemberEntitlementClient_SearchMemberEntitlementsDecodesThePagedObject(t *testing.T) {
	c, last := newEntitlementClientsMemberClient(t, http.StatusOK, `{
 "continuationToken":"more",
 "totalCount":2,
 "items":[{"id":"11111111-1111-1111-1111-111111111111","member":{"principalName":"a@example.invalid"},"accessLevel":{"gitHubLicenseType":"none"}}]
}`)
	token := "t0"

	page, err := c.SearchMemberEntitlements(context.Background(), memberentitlementmanagement.SearchMemberEntitlementsArgs{ContinuationToken: &token})
	require.NoError(t, err)
	require.NotNil(t, page.Items)
	require.Len(t, *page.Items, 1)
	assert.Equal(t, "more", *page.ContinuationToken)
	assert.Equal(t, 2, *page.TotalCount)
	assert.Equal(t, "a@example.invalid", *(*page.Items)[0].Member.PrincipalName)
	assert.Equal(t, "continuationToken=t0", last.query)
}

func TestMemberEntitlementClient_UsersSummaryCarriesMsdnExpiredAndGitHubLicenseType(t *testing.T) {
	c, last := newEntitlementClientsMemberClient(t, http.StatusOK, `{"licenses":[{"licenseName":"Basic","source":"account","accountLicenseType":"express","msdnLicenseType":"none","gitHubLicenseType":"none","disabled":0,"msdnExpired":3,"total":5,"available":0,"assigned":5,"includedQuantity":5,"isPurchasable":true,"totalAfterNextBillingDate":5}]}`)

	sum, err := c.GetUsersSummary(context.Background(), memberentitlementmanagement.GetUsersSummaryArgs{})
	require.NoError(t, err)
	require.NotNil(t, sum.Licenses)
	lic := (*sum.Licenses)[0]
	require.NotNil(t, lic.MsdnExpired)
	assert.Equal(t, 3, *lic.MsdnExpired)
	require.NotNil(t, lic.GitHubLicenseType)
	assert.Equal(t, licensing.GitHubLicenseTypeValues.None, *lic.GitHubLicenseType)
	assert.Equal(t, "/_apis/userentitlementsummary", strings.ToLower(last.path))
}

func TestMemberEntitlementClient_GetUserEntitlementByDescriptor(t *testing.T) {
	c, last := newEntitlementClientsMemberClient(t, http.StatusOK, `{"id":"11111111-1111-1111-1111-111111111111"}`)
	desc := "aad.abc"

	user, err := c.GetUserEntitlement(context.Background(), memberentitlementmanagement.GetUserEntitlementArgs{UserDescriptor: &desc})
	require.NoError(t, err)
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", user.Id.String())
	assert.Equal(t, "/_apis/userentitlements/aad.abc", strings.ToLower(last.path))
	assert.Equal(t, http.MethodGet, last.method)
}

func TestMemberEntitlementClient_GetGroupEntitlementByDescriptor(t *testing.T) {
	c, last := newEntitlementClientsMemberClient(t, http.StatusOK, `{"id":"22222222-2222-2222-2222-222222222222"}`)
	desc := "vssgp.abc"

	group, err := c.GetGroupEntitlement(context.Background(), memberentitlementmanagement.GetGroupEntitlementArgs{GroupDescriptor: &desc})
	require.NoError(t, err)
	assert.Equal(t, "22222222-2222-2222-2222-222222222222", group.Id.String())
	assert.Equal(t, "/_apis/groupentitlements/vssgp.abc", strings.ToLower(last.path))
}

func TestMemberEntitlementClient_DescriptorLookupNeedsExactlyOneKey(t *testing.T) {
	c, last := newEntitlementClientsMemberClient(t, http.StatusOK, `{}`)
	id := uuid.New()
	desc := "aad.abc"

	_, err := c.GetUserEntitlement(context.Background(), memberentitlementmanagement.GetUserEntitlementArgs{})
	assert.Error(t, err, "neither id nor descriptor")
	_, err = c.GetUserEntitlement(context.Background(), memberentitlementmanagement.GetUserEntitlementArgs{UserId: &id, UserDescriptor: &desc})
	assert.Error(t, err, "both id and descriptor")
	_, err = c.GetGroupEntitlement(context.Background(), memberentitlementmanagement.GetGroupEntitlementArgs{})
	assert.Error(t, err, "neither id nor descriptor")
	_, err = c.GetGroupEntitlement(context.Background(), memberentitlementmanagement.GetGroupEntitlementArgs{GroupId: &id, GroupDescriptor: &desc})
	assert.Error(t, err, "both id and descriptor")
	empty := ""
	_, err = c.GetUserEntitlement(context.Background(), memberentitlementmanagement.GetUserEntitlementArgs{UserDescriptor: &empty})
	assert.Error(t, err, "empty descriptor")
	assert.Empty(t, last.method, "no request must reach the service on bad arguments")
}

func TestMemberEntitlementClient_GetUserEntitlementByIdStillUsesTheIdRoute(t *testing.T) {
	c, last := newEntitlementClientsMemberClient(t, http.StatusOK, `{}`)
	id := uuid.New()

	_, err := c.GetUserEntitlement(context.Background(), memberentitlementmanagement.GetUserEntitlementArgs{UserId: &id})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/userentitlements/"+id.String(), strings.ToLower(last.path))
}
