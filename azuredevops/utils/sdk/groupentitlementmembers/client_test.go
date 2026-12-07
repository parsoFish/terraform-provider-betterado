//go:build all || groupentitlementmembers

package groupentitlementmembers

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

const groupEntitlementMembersLocationsBody = `{"count":1,"value":[
{"id":"45a36e53-5286-4518-aa72-2d29f7acc5d8","area":"MemberEntitlementManagement","resourceName":"Members","routeTemplate":"_apis/GroupEntitlements/{groupId}/{resource}/{memberId}","resourceVersion":1,"minVersion":"3.1","maxVersion":"7.2","releasedVersion":"0.0"}]}`

// groupEntitlementMembersWrite writes a fixture body, failing the test when the write fails.
func groupEntitlementMembersWrite(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	if _, err := w.Write([]byte(body)); err != nil {
		t.Errorf("writing the fixture response: %v", err)
	}
}

func groupEntitlementMembersTestClient(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodOptions {
			groupEntitlementMembersWrite(t, w, groupEntitlementMembersLocationsBody)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	conn := azuredevops.NewAnonymousConnection(srv.URL)
	return &ClientImpl{Client: *conn.GetClientByUrl(srv.URL)}
}

func TestGroupEntitlementMembers_ReadsPageAndToken(t *testing.T) {
	var gotPath string
	var gotQuery map[string][]string
	c := groupEntitlementMembersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.Query()
		groupEntitlementMembersWrite(t, w, `{"members":[{"id":"22222222-2222-2222-2222-222222222222","accessLevel":{"accountLicenseType":"express","licensingSource":"account","status":"active"},"user":{"displayName":"Jane Doe","principalName":"jane@fabrikam.example"}}],"continuationToken":"next","totalCount":-1,"items":[]}`)
	})
	group := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	max, token := 50, "tok"
	got, err := c.GetGroupMembers(context.Background(), GetGroupMembersArgs{GroupId: &group, MaxResults: &max, PagingToken: &token})
	require.NoError(t, err)
	assert.Equal(t, "/_apis/GroupEntitlements/11111111-1111-1111-1111-111111111111/Members", gotPath)
	assert.Equal(t, []string{"50"}, gotQuery["maxResults"])
	assert.Equal(t, []string{"tok"}, gotQuery["pagingToken"])
	require.Len(t, *got.Members, 1)
	assert.Equal(t, "Jane Doe", *(*got.Members)[0].User.DisplayName)
	require.NotNil(t, got.ContinuationToken)
	assert.Equal(t, "next", *got.ContinuationToken)
}

func TestGroupEntitlementMembers_GroupIdIsRequired(t *testing.T) {
	c := groupEntitlementMembersTestClient(t, func(http.ResponseWriter, *http.Request) { t.Fatal("no request expected") })
	_, err := c.GetGroupMembers(context.Background(), GetGroupMembersArgs{})
	require.Error(t, err)
}

func TestGroupEntitlementMembers_ErrorStatusIsReturned(t *testing.T) {
	c := groupEntitlementMembersTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		groupEntitlementMembersWrite(t, w, `{"message":"This id does not belong to a group."}`)
	})
	group := uuid.New()
	_, err := c.GetGroupMembers(context.Background(), GetGroupMembersArgs{GroupId: &group})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not belong to a group")
}
