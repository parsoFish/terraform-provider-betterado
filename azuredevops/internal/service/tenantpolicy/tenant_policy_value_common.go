// Package tenantpolicy holds the betterado_tenant_policy resource and data
// source: one tenant policy (a setting the Microsoft Entra tenant applies to
// every organisation it backs) as a name and a boolean value.
package tenantpolicy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tenantpolicyvalues"
)

// tenantPolicyValueNamePattern is the shape of a tenant policy name
// (Policy.AllowOrgAccessOutsideTenant, ...).
var tenantPolicyValueNamePattern = regexp.MustCompile(`^Policy\.[A-Za-z0-9]+$`)

// tenantPolicyValueConverge bounds the wait for a written value to show on
// read: the service answers the first reads after a write with the old value.
type tenantPolicyValueConverge struct {
	timeout  time.Duration
	interval time.Duration
}

var defaultTenantPolicyValueConverge = tenantPolicyValueConverge{timeout: 90 * time.Second, interval: 2 * time.Second}

// tenantPolicyValuePrivate is the part of the framework's private state the
// resource uses; tests replace it.
type tenantPolicyValuePrivate interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// tenantPolicyValueClient returns the tenant policy client of the provider or
// an error when the provider is not configured.
func tenantPolicyValueClient(c *client.AggregatedClient) (tenantpolicyvalues.Client, error) {
	if c == nil || c.TenantPolicyValuesClient == nil {
		return nil, errors.New("the provider has not been configured")
	}
	return c.TenantPolicyValuesClient, nil
}

// tenantPolicyValueAwait polls the policy until it reads back as want, so a
// stale read straight after a write is never taken for the result. It stops
// with a clear error at the timeout or when ctx ends.
func tenantPolicyValueAwait(ctx context.Context, tc tenantpolicyvalues.Client, name string, want bool, cfg tenantPolicyValueConverge) error {
	deadline := time.NewTimer(cfg.timeout)
	defer deadline.Stop()
	last := "no value"
	for {
		policy, err := tc.GetPolicy(ctx, name)
		if err != nil {
			return fmt.Errorf("reading tenant policy %q after the write: %w", name, err)
		}
		if policy != nil {
			if policy.Value == want {
				return nil
			}
			last = fmt.Sprintf("%t", policy.Value)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for tenant policy %q to read back as %t: %w", name, want, ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("tenant policy %q still reads back as %s %s after it was set to %t", name, last, cfg.timeout, want)
		case <-time.After(cfg.interval):
		}
	}
}
