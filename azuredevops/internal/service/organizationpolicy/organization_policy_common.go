// Package organizationpolicy holds the betterado_organization_policy resource
// and data source: one organisation policy (public projects, third-party OAuth
// access, SSH, ...) as a name and a boolean value.
package organizationpolicy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationpolicy"
)

// organizationPolicyNamePattern is the shape of the policy names the service
// documents (Policy.AllowAnonymousAccess, Policy.LogAuditEvents, ...).
var organizationPolicyNamePattern = regexp.MustCompile(`^Policy\.[A-Za-z0-9]+$`)

// organizationPolicyConverge bounds the wait for a written value to show on
// read: the service answers the first reads after a write with the old value.
type organizationPolicyConverge struct {
	timeout  time.Duration
	interval time.Duration
}

var defaultOrganizationPolicyConverge = organizationPolicyConverge{timeout: 90 * time.Second, interval: 2 * time.Second}

// organizationPolicyPrivate is the part of the framework's private state the
// resource uses; tests replace it.
type organizationPolicyPrivate interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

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

// organizationPolicyAwaitValue polls the policy until it reads back as want, so
// a stale read straight after a write is never taken for the result. It stops
// with a clear error at the timeout or when ctx ends.
func organizationPolicyAwaitValue(ctx context.Context, pc organizationpolicy.Client, name string, want bool, cfg organizationPolicyConverge) error {
	deadline := time.NewTimer(cfg.timeout)
	defer deadline.Stop()
	var last bool
	for {
		policy, err := pc.GetPolicy(ctx, name)
		if err != nil {
			return fmt.Errorf("reading policy %q after the write: %w", name, err)
		}
		if policy.Value == want {
			return nil
		}
		last = policy.Value
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for policy %q to read back as %t: %w", name, want, ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("policy %q still reads back as %t %s after it was set to %t", name, last, cfg.timeout, want)
		case <-time.After(cfg.interval):
		}
	}
}
