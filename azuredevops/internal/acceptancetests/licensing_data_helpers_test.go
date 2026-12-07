//go:build all || data_group_entitlements || data_group_licensing_rule || data_group_licensing_rules || data_licensing_account_usage || data_licensing_account_assigned_extensions || resource_licensing_extension_assignment

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Helpers shared by the licensing and group entitlement data source acceptance
// tests, which carry different build tags. Everything here only reads.

// licensingAccServiceURL builds https://<service>.dev.azure.com/<org>/<path> from the
// organisation URL of the test environment; it is the url recorded as live evidence.
func licensingAccServiceURL(service, path string) string {
	org := strings.TrimPrefix(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), "https://dev.azure.com/")
	return fmt.Sprintf("https://%s.dev.azure.com/%s/%s", service, org, path)
}

// licensingAccGroupEntitlements lists the group entitlements of the organisation.
func licensingAccGroupEntitlements() ([]memberentitlementmanagement.GroupEntitlement, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building the Azure DevOps client: %w", err)
	}
	found, err := clients.MemberEntitleManagementClient.GetGroupEntitlements(clients.Ctx, memberentitlementmanagement.GetGroupEntitlementsArgs{})
	if err != nil {
		return nil, fmt.Errorf("listing group entitlements: %w", err)
	}
	if found == nil {
		return nil, nil
	}
	return *found, nil
}

// licensingAccRequireGroupEntitlement skips the test when the organisation holds no
// group entitlement whose group has a descriptor: the licensing rule tests read one.
// It returns the first such entitlement, the one the data source lists first.
func licensingAccRequireGroupEntitlement(t *testing.T) memberentitlementmanagement.GroupEntitlement {
	t.Helper()
	testutils.PreCheck(t, nil)
	all, err := licensingAccGroupEntitlements()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 || all[0].Group == nil || all[0].Group.Descriptor == nil || all[0].Id == nil {
		t.Skip("the organisation holds no group entitlement to read a licensing rule of")
	}
	return all[0]
}

// licensingAccStateAttr returns one attribute of a resource or data source in the state.
func licensingAccStateAttr(s *terraform.State, address, key string) (string, error) {
	rs, ok := s.RootModule().Resources[address]
	if !ok {
		return "", fmt.Errorf("%s not found in the state", address)
	}
	return rs.Primary.Attributes[key], nil
}
