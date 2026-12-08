// Package organizationpolicy holds the betterado_organization_policy and
// betterado_organization_policies data sources: organisation policies (public
// projects, third-party OAuth access, SSH, ...) as a name and a boolean value.
// They only read: no resource writes a policy, because the one policy that was
// safe to write is not listed in the test organisation.
package organizationpolicy

import (
	"context"
	"errors"
	"regexp"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationpolicy"
)

// organizationPolicyNamePattern is the shape of the policy names the service
// documents (Policy.AllowAnonymousAccess, Policy.LogAuditEvents, ...).
var organizationPolicyNamePattern = regexp.MustCompile(`^Policy\.[A-Za-z0-9]+$`)

// organizationPolicyClient returns the policy client of the provider or an
// error when the provider is not configured.
func organizationPolicyClient(c *client.AggregatedClient) (organizationpolicy.Client, error) {
	if c == nil || c.OrgPolicyValuesClient == nil {
		return nil, errors.New("the provider has not been configured")
	}
	return c.OrgPolicyValuesClient, nil
}

// organizationPolicyRead is a policy with the description the service gives it.
type organizationPolicyRead struct {
	Policy      organizationpolicy.Policy
	Description string
	MoreInfo    string
}

// organizationPolicyFetch reads the value and the description of a policy.
func organizationPolicyFetch(ctx context.Context, pc organizationpolicy.Client, name string) (*organizationPolicyRead, error) {
	policy, err := pc.GetPolicy(ctx, name)
	if err != nil {
		return nil, err
	}
	info, err := pc.GetPolicyInformation(ctx, name)
	if err != nil {
		return nil, err
	}
	return &organizationPolicyRead{Policy: *policy, Description: info.Description, MoreInfo: info.MoreInfoLink}, nil
}
