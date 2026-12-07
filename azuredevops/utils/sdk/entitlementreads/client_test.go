//go:build all || entitlementreads

package entitlementreads

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const entitlementReadsTestUser = "11111111-2222-3333-4444-555555555555"

// entitlementReadsLocations is the resource-location document the SDK asks for
// (OPTIONS) before it can build a URL.
func entitlementReadsLocations() string {
	entry := func(id, area, resource, template string) string {
		return fmt.Sprintf(`{"id":%q,"area":%q,"resourceName":%q,"routeTemplate":%q,"resourceVersion":1,"minVersion":"1.0","maxVersion":"7.2","releasedVersion":"0.0"}`,
			id, area, resource, template)
	}
	entries := []string{
		entry(extensionStatusLocationID, "Licensing", "ExtensionEntitlements", "_apis/{area}/{resource}/all/{extensionId}"),
		entry(userExtensionsLocationID, "Licensing", "ExtensionEntitlements", "_apis/{area}/{resource}/{userId}"),
		entry(memberEntitlementsLocation, "MemberEntitlementManagement", "MemberEntitlements", "_apis/{resource}/{memberId}"),
		entry(userEntitlementsLocation, "MemberEntitlementManagement", "UserEntitlements", "_apis/{resource}/{userDescriptor}"),
		entry(userEntitlementSummaryLocID, "MemberEntitlementManagement", "UserEntitlementSummary", "_apis/{resource}"),
	}
	return fmt.Sprintf(`{"count":%d,"value":[%s]}`, len(entries), strings.Join(entries, ","))
}

type entitlementReadsRequest struct{ method, path, query string }

// newEntitlementReadsClient answers every non-OPTIONS request with the given
// status and body and records the last one.
func newEntitlementReadsClient(t *testing.T, status int, reply string) (Client, *entitlementReadsRequest) {
	t.Helper()
	last := &entitlementReadsRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			_, _ = w.Write([]byte(entitlementReadsLocations()))
			return
		}
		*last = entitlementReadsRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	c := azuredevops.NewAnonymousConnection(srv.URL).GetClientByUrl(srv.URL)
	return &ClientImpl{Licensing: *c, MemberEntitlement: *c}, last
}

func entitlementReadsStr(s string) *string { return &s }

func TestEntitlementReads_GetExtensionStatusForUsers(t *testing.T) {
	body := `{"count":2,"value":{"u1":{"assignmentStatus":"notAssigned","sourceCollectionName":null},"u2":{"assignmentStatus":"assigned","sourceCollectionName":"Contoso"}}}`
	c, last := newEntitlementReadsClient(t, 200, body)
	got, err := c.GetExtensionStatusForUsers(context.Background(), GetExtensionStatusForUsersArgs{ExtensionId: entitlementReadsStr("ms.vss-code-search")})
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, last.method)
	assert.Equal(t, "/_apis/Licensing/ExtensionEntitlements/all/ms.vss-code-search", last.path)
	require.Len(t, got, 2)
	assert.Equal(t, "notAssigned", *got["u1"].AssignmentStatus)
	assert.Nil(t, got["u1"].SourceCollectionName)
	assert.Equal(t, "Contoso", *got["u2"].SourceCollectionName)
}

func TestEntitlementReads_GetExtensionStatusForUsers_RequiresExtensionID(t *testing.T) {
	c, _ := newEntitlementReadsClient(t, 200, `{}`)
	for name, id := range map[string]*string{"nil": nil, "blank": entitlementReadsStr("  ")} {
		t.Run(name, func(t *testing.T) {
			_, err := c.GetExtensionStatusForUsers(context.Background(), GetExtensionStatusForUsersArgs{ExtensionId: id})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "ExtensionId")
		})
	}
}

func TestEntitlementReads_GetExtensionStatusForUsers_ServiceError(t *testing.T) {
	c, _ := newEntitlementReadsClient(t, 500, `{"message":"boom"}`)
	_, err := c.GetExtensionStatusForUsers(context.Background(), GetExtensionStatusForUsersArgs{ExtensionId: entitlementReadsStr("a.b")})
	require.Error(t, err)
}

func TestEntitlementReads_GetExtensionStatusForUsers_BadBody(t *testing.T) {
	c, _ := newEntitlementReadsClient(t, 200, `{"count":1,"value":["not","a","map"]}`)
	_, err := c.GetExtensionStatusForUsers(context.Background(), GetExtensionStatusForUsersArgs{ExtensionId: entitlementReadsStr("a.b")})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "a.b")
}

func TestEntitlementReads_GetExtensionsAssignedToUser_Empty(t *testing.T) {
	c, last := newEntitlementReadsClient(t, 200, `{"count":0,"value":{}}`)
	id := uuid.MustParse(entitlementReadsTestUser)
	got, err := c.GetExtensionsAssignedToUser(context.Background(), GetExtensionsAssignedToUserArgs{UserId: &id})
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, "/_apis/Licensing/ExtensionEntitlements/"+entitlementReadsTestUser, last.path)
}

func TestEntitlementReads_GetExtensionsAssignedToUser_Shapes(t *testing.T) {
	body := `{"count":4,"value":{
	  "z.obj":{"extensionGalleryId":"z.obj","licensingSource":"account","assignmentSource":"explicit"},
	  "a.str":"msdn",
	  "m.null":null,
	  "b.obj":{"licensingSource":"trial"}}}`
	c, _ := newEntitlementReadsClient(t, 200, body)
	id := uuid.MustParse(entitlementReadsTestUser)
	got, err := c.GetExtensionsAssignedToUser(context.Background(), GetExtensionsAssignedToUserArgs{UserId: &id})
	require.NoError(t, err)
	require.Len(t, got, 4)
	// Sorted by extension id.
	ids := []string{got[0].ExtensionID, got[1].ExtensionID, got[2].ExtensionID, got[3].ExtensionID}
	assert.Equal(t, []string{"a.str", "b.obj", "m.null", "z.obj"}, ids)
	assert.Equal(t, "msdn", *got[0].LicensingSource)
	assert.Nil(t, got[0].AssignmentSource)
	assert.Equal(t, "trial", *got[1].LicensingSource)
	assert.Nil(t, got[2].LicensingSource)
	assert.Equal(t, "z.obj", *got[3].ExtensionGalleryID)
	assert.Equal(t, "explicit", *got[3].AssignmentSource)
}

func TestEntitlementReads_GetExtensionsAssignedToUser_UnexpectedShape(t *testing.T) {
	c, _ := newEntitlementReadsClient(t, 200, `{"count":1,"value":{"a.b":42}}`)
	id := uuid.MustParse(entitlementReadsTestUser)
	_, err := c.GetExtensionsAssignedToUser(context.Background(), GetExtensionsAssignedToUserArgs{UserId: &id})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"a.b"`)
}

func TestEntitlementReads_GetExtensionsAssignedToUser_RequiresUserID(t *testing.T) {
	c, _ := newEntitlementReadsClient(t, 200, `{}`)
	_, err := c.GetExtensionsAssignedToUser(context.Background(), GetExtensionsAssignedToUserArgs{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "UserId")
}

func TestEntitlementReads_SearchUserEntitlements(t *testing.T) {
	body := `{"members":[{"id":"dup"}],"continuationToken":"next","totalCount":7,"items":[
	  {"id":"e1","user":{"principalName":"a@contoso.test","origin":"aad","subjectKind":"user"},
	   "accessLevel":{"accountLicenseType":"express","licensingSource":"account","gitHubLicenseType":"none"},
	   "dateCreated":"2024-01-02T03:04:05Z","lastAccessedDate":"0001-01-01T00:00:00Z",
	   "extensions":[{"id":"x.y","name":"X","source":"account","assignmentSource":"unknown"}],
	   "projectEntitlements":[{"projectRef":{"id":"p1","name":"Fabrikam"},"group":{"groupType":"projectReader","displayName":"Readers"},"teamRefs":[{"id":"t1","name":"T"}],"assignmentSource":"unknown","projectPermissionInherited":"notSet"}],
	   "groupAssignments":[{"id":"g1","group":{"displayName":"G","origin":"vsts"},"licenseRule":{"status":"applied"}}]}]}`
	c, last := newEntitlementReadsClient(t, 200, body)
	args := SearchEntitlementsArgs{
		ContinuationToken: entitlementReadsStr("tok"),
		Filter:            entitlementReadsStr("name eq 'a'"),
		OrderBy:           entitlementReadsStr("name desc"),
		Select:            entitlementReadsStr("projects,extensions"),
	}
	page, err := c.SearchUserEntitlements(context.Background(), args)
	require.NoError(t, err)
	assert.Equal(t, "/_apis/UserEntitlements", last.path)
	for _, want := range []string{"continuationToken=tok", "%24filter=name+eq+%27a%27", "%24orderBy=name+desc", "select=projects%2Cextensions"} {
		assert.Contains(t, last.query, want)
	}
	assert.Equal(t, "next", *page.ContinuationToken)
	assert.Equal(t, 7, *page.TotalCount)
	rows := page.Rows()
	require.Len(t, rows, 1, "items win over the duplicate members list")
	row := rows[0]
	assert.Equal(t, "e1", *row.Id)
	assert.Equal(t, "a@contoso.test", *row.Subject().PrincipalName)
	assert.Equal(t, "express", *row.AccessLevel.AccountLicenseType)
	assert.Equal(t, "Fabrikam", *(*row.ProjectEntitlements)[0].ProjectRef.Name)
	assert.Equal(t, "t1", *(*(*row.ProjectEntitlements)[0].TeamRefs)[0].Id)
	assert.Equal(t, "x.y", *(*row.Extensions)[0].Id)
	assert.Equal(t, "applied", *(*row.GroupAssignments)[0].LicenseRule.Status)
}

func TestEntitlementReads_SearchUserEntitlements_MembersOnly(t *testing.T) {
	c, _ := newEntitlementReadsClient(t, 200, `{"members":[{"id":"only"}],"continuationToken":null}`)
	page, err := c.SearchUserEntitlements(context.Background(), SearchEntitlementsArgs{})
	require.NoError(t, err)
	require.Len(t, page.Rows(), 1)
	assert.Nil(t, page.ContinuationToken)
}

func TestEntitlementReads_SearchUserEntitlements_NoRows(t *testing.T) {
	c, last := newEntitlementReadsClient(t, 200, `{"continuationToken":null,"totalCount":0}`)
	page, err := c.SearchUserEntitlements(context.Background(), SearchEntitlementsArgs{})
	require.NoError(t, err)
	assert.Empty(t, page.Rows())
	assert.Empty(t, last.query)
}

func TestEntitlementReads_SearchMemberEntitlements(t *testing.T) {
	body := `{"continuationToken":null,"totalCount":1,"items":[{"id":"m1","member":{"principalName":"b@contoso.test","origin":"aad"},"accessLevel":{"licenseDisplayName":"Basic"}}]}`
	c, last := newEntitlementReadsClient(t, 200, body)
	page, err := c.SearchMemberEntitlements(context.Background(), SearchEntitlementsArgs{Filter: entitlementReadsStr("licenseId eq 'Account-Express'")})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/MemberEntitlements", last.path)
	assert.Contains(t, last.query, "%24filter=licenseId")
	rows := page.Rows()
	require.Len(t, rows, 1)
	assert.Equal(t, "b@contoso.test", *rows[0].Subject().PrincipalName)
	assert.Equal(t, "Basic", *rows[0].AccessLevel.LicenseDisplayName)
}

func TestEntitlementReads_SearchEntitlements_ServiceError(t *testing.T) {
	c, _ := newEntitlementReadsClient(t, 400, `{"message":"Invalid filter"}`)
	_, err := c.SearchMemberEntitlements(context.Background(), SearchEntitlementsArgs{})
	require.Error(t, err)
	_, err = c.SearchUserEntitlements(context.Background(), SearchEntitlementsArgs{})
	require.Error(t, err)
}

func TestEntitlementReads_GetUsersSummary(t *testing.T) {
	body := `{"licenses":[{"licenseName":"Basic","source":"account","accountLicenseType":"express","msdnLicenseType":"none","gitHubLicenseType":"none","disabled":1,"msdnExpired":2,"totalAfterNextBillingDate":5,"isPurchasable":true,"total":5,"available":0,"assigned":5,"includedQuantity":5}],
	 "extensions":[],
	 "projectRefs":[{"id":"p1","name":"Contoso Web"}],
	 "groupOptions":[{"group":{"groupType":"projectReader","displayName":"Project Readers"},"accessLevel":{"licenseDisplayName":"Basic"}}],
	 "availableAccessLevels":[{"licensingSource":"account","accountLicenseType":"stakeholder"}],
	 "defaultAccessLevel":{"licensingSource":"account","accountLicenseType":"stakeholder","assignmentSource":"none"}}`
	c, last := newEntitlementReadsClient(t, 200, body)
	summary, err := c.GetUsersSummary(context.Background(), GetUsersSummaryArgs{Select: entitlementReadsStr("Licenses,Projects")})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/UserEntitlementSummary", last.path)
	assert.Equal(t, "select=Licenses%2CProjects", last.query)
	require.Len(t, *summary.Licenses, 1)
	licence := (*summary.Licenses)[0]
	assert.Equal(t, "Basic", *licence.LicenseName)
	assert.Equal(t, 2, *licence.MsdnExpired)
	assert.Equal(t, 1, *licence.Disabled)
	assert.True(t, *licence.IsPurchasable)
	assert.Equal(t, "Contoso Web", *(*summary.ProjectRefs)[0].Name)
	assert.Equal(t, "projectReader", *(*summary.GroupOptions)[0].Group.GroupType)
	assert.Equal(t, "stakeholder", *(*summary.AvailableAccessLevels)[0].AccountLicenseType)
	assert.Equal(t, "none", *summary.DefaultAccessLevel.AssignmentSource)
}

func TestEntitlementReads_GetUsersSummary_NoSelectSendsNoQuery(t *testing.T) {
	c, last := newEntitlementReadsClient(t, 200, `{}`)
	_, err := c.GetUsersSummary(context.Background(), GetUsersSummaryArgs{})
	require.NoError(t, err)
	assert.Empty(t, last.query)
}

func TestEntitlementReads_GetUsersSummary_ServiceError(t *testing.T) {
	c, _ := newEntitlementReadsClient(t, 500, `{"message":"boom"}`)
	_, err := c.GetUsersSummary(context.Background(), GetUsersSummaryArgs{})
	require.Error(t, err)
}
