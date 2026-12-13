//go:build all || resource_user_entitlement || data_user_entitlement

package acceptancetests

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
)

// checkUserEntitlementAccountMatchesLicensing compares the account_entitlement
// attributes with the licensing API's entitlement of the same user.
func checkUserEntitlementAccountMatchesLicensing(attrs map[string]string, id uuid.UUID) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("failed to build ADO client: %v", err)
	}
	ae, err := clients.LicensingClient.GetAccountEntitlement(context.Background(), licensing.GetAccountEntitlementArgs{UserId: &id})
	if err != nil {
		return fmt.Errorf("reading the licensing entitlement of %s: %v", id, err)
	}
	if ae.Rights == nil || ae.Rights.Level == nil || ae.Origin == nil {
		return fmt.Errorf("the licensing entitlement of %s carries no rights level or origin", id)
	}
	if attrs["account_entitlement.rights_level"] != string(*ae.Rights.Level) {
		return fmt.Errorf("account_entitlement.rights_level %q, the service has %q", attrs["account_entitlement.rights_level"], *ae.Rights.Level)
	}
	if attrs["account_entitlement.origin"] != string(*ae.Origin) {
		return fmt.Errorf("account_entitlement.origin %q, the service has %q", attrs["account_entitlement.origin"], *ae.Origin)
	}
	if ae.AssignmentDate != nil && attrs["account_entitlement.assignment_date"] != ae.AssignmentDate.Time.UTC().Format(time.RFC3339) {
		return fmt.Errorf("account_entitlement.assignment_date %q, the service has %s",
			attrs["account_entitlement.assignment_date"], ae.AssignmentDate.Time.UTC().Format(time.RFC3339))
	}
	return nil
}
