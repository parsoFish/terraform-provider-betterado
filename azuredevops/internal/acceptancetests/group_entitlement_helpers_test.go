//go:build (all || resource_group_entitlement || data_group_entitlement) && !exclude_resource_group_entitlement && !exclude_data_group_entitlement

package acceptancetests

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// groupEntitlementOptInVar is the operator's opt-in for every test that creates
// a group entitlement: it names a real Entra group the operator supplied, and
// without it no licence rule is created in the live organisation.
const groupEntitlementOptInVar = "AZDO_TEST_AAD_GROUP_ID"

// groupEntitlementFetch reads the group entitlement a state resource points at.
func groupEntitlementFetch(res *terraform.ResourceState) (*memberentitlementmanagement.GroupEntitlement, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("failed to build ADO client: %v", err)
	}
	id, err := uuid.Parse(res.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("Parsing GroupEntitlement ID, got %s: %v", res.Primary.ID, err)
	}
	return clients.MemberEntitleManagementClient.GetGroupEntitlement(context.Background(),
		memberentitlementmanagement.GetGroupEntitlementArgs{GroupId: &id})
}

// checkGroupEntitlementDestroyed verifies that all group entitlements referenced
// in the state are gone after terraform destroy: a 404, or the entitlement of a
// deleted group. The service can serve the old object for a few seconds, so the
// lookup is retried.
func checkGroupEntitlementDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_group_entitlement" {
			continue
		}
		res := res
		err := testutils.EventuallyGone(func() error {
			groupEntitlement, err := groupEntitlementFetch(res)
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					return nil
				}
				return fmt.Errorf("Bad: Get GroupEntitlement: %+v", err)
			}
			if groupEntitlement == nil || groupEntitlement.Id == nil {
				return nil
			}
			if groupEntitlement.Group != nil && groupEntitlement.Group.IsDeleted != nil && *groupEntitlement.Group.IsDeleted {
				return nil
			}
			return fmt.Errorf("GroupEntitlement %s still exists after destroy", res.Primary.ID)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
