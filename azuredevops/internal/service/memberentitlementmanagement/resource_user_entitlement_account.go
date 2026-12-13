package memberentitlementmanagement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// userEntitlementAccountAttrTypes is the object type of account_entitlement,
// the licensing view of a user's entitlement (the Licensing API, which names
// the rights level, the licensing origin and the assignment and sync dates the
// member entitlement API does not carry).
var userEntitlementAccountAttrTypes = map[string]attr.Type{
	"rights_level":            types.StringType,
	"rights_reason":           types.StringType,
	"origin":                  types.StringType,
	"assignment_date":         types.StringType,
	"external_last_sync_date": types.StringType,
	"last_updated":            types.StringType,
}

// userEntitlementAccountTime renders a licensing date. The service uses the
// zero time for "never", which becomes null.
func userEntitlementAccountTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() || t.Time.Year() <= 1 {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// flattenUserEntitlementAccount maps the licensing entitlement to the
// account_entitlement object; nil gives a null object.
func flattenUserEntitlementAccount(ae *licensing.AccountEntitlement) (types.Object, diag.Diagnostics) {
	if ae == nil {
		return types.ObjectNull(userEntitlementAccountAttrTypes), nil
	}
	level := types.StringNull()
	reason := types.StringNull()
	if ae.Rights != nil {
		if ae.Rights.Level != nil {
			level = types.StringValue(string(*ae.Rights.Level))
		}
		reason = userEntitlementString(ae.Rights.Reason)
	}
	origin := types.StringNull()
	if ae.Origin != nil {
		origin = types.StringValue(string(*ae.Origin))
	}
	return types.ObjectValue(userEntitlementAccountAttrTypes, map[string]attr.Value{
		"rights_level":            level,
		"rights_reason":           reason,
		"origin":                  origin,
		"assignment_date":         userEntitlementAccountTime(ae.AssignmentDate),
		"external_last_sync_date": userEntitlementAccountTime(ae.ExternalLastSyncDate),
		"last_updated":            userEntitlementAccountTime(ae.LastUpdated),
	})
}

// userEntitlementAccountFetch reads the licensing view of one user. The service
// answering that the user has no account entitlement gives a null object; any
// other failure is an error.
func userEntitlementAccountFetch(ctx context.Context, c *client.AggregatedClient, id uuid.UUID) (types.Object, diag.Diagnostics) {
	if c.LicensingClient == nil {
		return types.ObjectNull(userEntitlementAccountAttrTypes), diag.Diagnostics{
			diag.NewErrorDiagnostic("Licensing client not configured", "The provider has no licensing client."),
		}
	}
	ae, err := c.LicensingClient.GetAccountEntitlement(ctx, licensing.GetAccountEntitlementArgs{UserId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return types.ObjectNull(userEntitlementAccountAttrTypes), nil
		}
		return types.ObjectNull(userEntitlementAccountAttrTypes), diag.Diagnostics{
			diag.NewErrorDiagnostic("Error reading the account entitlement", fmt.Sprintf("reading the licensing entitlement of user %s: %s", id, err)),
		}
	}
	return flattenUserEntitlementAccount(ae)
}

// flattenUserEntitlementWithAccount writes the member entitlement into model
// and then the licensing view of the same user.
func flattenUserEntitlementWithAccount(ctx context.Context, c *client.AggregatedClient, model *userEntitlementModel, ue *memberentitlementmanagement.UserEntitlement) diag.Diagnostics {
	diags := flattenUserEntitlementFramework(ctx, model, ue)
	if diags.HasError() {
		return diags
	}
	if ue.Id == nil {
		model.AccountEntitlement = types.ObjectNull(userEntitlementAccountAttrTypes)
		return diags
	}
	account, accountDiags := userEntitlementAccountFetch(ctx, c, *ue.Id)
	diags.Append(accountDiags...)
	model.AccountEntitlement = account
	return diags
}
