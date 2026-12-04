package acceptancetests

import (
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
)

// The subject helper is shared by the resource and the data source acceptance
// tests, which carry different build tags: it lives in an untagged file so each
// tag set builds on its own.

// userEntitlementDataSourceSubject is an entitlement already in the
// organisation, read with GET only: the test adds no user and no licence.
type userEntitlementDataSourceSubject struct {
	id            string
	principalName string
	licenceName   string
	status        string
}

func userEntitlementExistingSubject(t *testing.T) userEntitlementDataSourceSubject {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Skipf("no client to look up an existing user entitlement: %v", err)
	}
	page, err := clients.MemberEntitleManagementClient.SearchUserEntitlements(clients.Ctx,
		memberentitlementmanagement.SearchUserEntitlementsArgs{})
	if err != nil {
		t.Skipf("cannot search the organisation's user entitlements: %v", err)
	}
	if page != nil && page.Members != nil {
		for _, m := range *page.Members {
			if m.Id == nil || m.User == nil || m.User.PrincipalName == nil || m.AccessLevel == nil ||
				m.AccessLevel.LicenseDisplayName == nil || m.AccessLevel.Status == nil {
				continue
			}
			return userEntitlementDataSourceSubject{
				id:            m.Id.String(),
				principalName: *m.User.PrincipalName,
				licenceName:   *m.AccessLevel.LicenseDisplayName,
				status:        string(*m.AccessLevel.Status),
			}
		}
	}
	t.Skip("the organisation has no user entitlement to read")
	return userEntitlementDataSourceSubject{}
}
