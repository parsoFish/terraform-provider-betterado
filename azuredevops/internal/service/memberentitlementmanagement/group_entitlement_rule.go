package memberentitlementmanagement

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// readGroupEntitlementRule fills the attributes that only the licensing rule
// API carries (last_updated) from the rule of the group in model.Descriptor.
//
// A group without a licensing rule is not an error: the service answers 404,
// or a rule with no licence rule or no timestamp, and last_updated is then
// null. A token that may not read the rule (401 or 403) must not break a
// resource it can otherwise manage: the refusal is added to diags as a warning
// and last_updated is null. Any other failure is returned, never swallowed.
func (r *GroupEntitlementResource) readGroupEntitlementRule(ctx context.Context, model *groupEntitlementModel, diags *diag.Diagnostics) error {
	model.LastUpdated = types.StringNull()

	descriptor := groupEntitlementKnownString(model.Descriptor)
	if descriptor == "" {
		return nil
	}
	if r.client.LicensingRuleClient == nil {
		return fmt.Errorf("reading the licensing rule of group %s: the licensing rule client is not configured", descriptor)
	}

	rule, err := r.client.LicensingRuleClient.GetGroupLicensingRule(ctx,
		licensingrule.GetGroupLicensingRuleArgs{SubjectDescriptor: &descriptor})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil
		}
		if utils.ResponseWasStatusCode(err, http.StatusUnauthorized) || utils.ResponseWasStatusCode(err, http.StatusForbidden) {
			diags.AddWarning("Licensing rule not readable",
				fmt.Sprintf("Reading the licensing rule of group %s was refused, so last_updated is null: %s", descriptor, err))
			return nil
		}
		return fmt.Errorf("reading the licensing rule of group %s: %w", descriptor, err)
	}

	model.LastUpdated = groupEntitlementRuleLastUpdated(rule)
	return nil
}

// groupEntitlementRuleLastUpdated is the rule's last-updated time in RFC 3339
// form, null when the service gives none.
func groupEntitlementRuleLastUpdated(rule *licensingrule.GroupLicensingRule) types.String {
	if rule == nil || rule.LicenseRule == nil || rule.LicenseRule.LastUpdated == nil {
		return types.StringNull()
	}
	return types.StringValue(rule.LicenseRule.LastUpdated.Time.UTC().Format(time.RFC3339Nano))
}
