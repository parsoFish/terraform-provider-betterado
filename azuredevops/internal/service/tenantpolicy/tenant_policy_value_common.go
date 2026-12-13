// Package tenantpolicy holds the betterado_tenant_policy data source: one
// tenant policy (a setting the Microsoft Entra tenant applies to every
// organisation it backs) as a name and a boolean value. It only reads.
package tenantpolicy

import (
	"errors"
	"regexp"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tenantpolicyvalues"
)

// tenantPolicyValueNamePattern is the shape of a tenant policy name
// (Policy.AllowOrgAccessOutsideTenant, ...).
var tenantPolicyValueNamePattern = regexp.MustCompile(`^Policy\.[A-Za-z0-9]+$`)

// tenantPolicyValueClient returns the tenant policy client of the provider or
// an error when the provider is not configured.
func tenantPolicyValueClient(c *client.AggregatedClient) (tenantpolicyvalues.Client, error) {
	if c == nil || c.TenantPolicyValuesClient == nil {
		return nil, errors.New("the provider has not been configured")
	}
	return c.TenantPolicyValuesClient, nil
}
