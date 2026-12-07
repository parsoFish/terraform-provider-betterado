package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The service is eventually consistent after a write: a deployment group read
// straight after Create can be missing, and straight after Update can still carry
// the old name or description. State is therefore only set from a read that
// reflects what was written.
const (
	deploymentGroupSettleInterval = 2 * time.Second
	deploymentGroupSettleTimeout  = 2 * time.Minute
)

// deploymentGroupExpectation is what a write put in place. poolID is expected only
// when it is known and not zero.
type deploymentGroupExpectation struct {
	name        string
	description string
	poolID      types.Int64
}

// mismatches names every written value the observed model does not carry yet.
func (e deploymentGroupExpectation) mismatches(got deploymentGroupModel) []string {
	var out []string
	if e.name != got.Name.ValueString() {
		out = append(out, fmt.Sprintf("name is %q, want %q", got.Name.ValueString(), e.name))
	}
	if e.description != got.Description.ValueString() {
		out = append(out, fmt.Sprintf("description is %q, want %q", got.Description.ValueString(), e.description))
	}
	if !e.poolID.IsNull() && !e.poolID.IsUnknown() && e.poolID.ValueInt64() != 0 && !e.poolID.Equal(got.PoolID) {
		out = append(out, fmt.Sprintf("pool_id is %s, want %s", got.PoolID, e.poolID))
	}
	return out
}

// settle reads the deployment group until the read reflects the expectation, then
// stores that read in model. The wait is bounded, stops with ctx and ends in an
// error naming what never reflected the write. A read error other than a group that
// is not visible yet is returned at once.
func (r *DeploymentGroupResource) settle(ctx context.Context, model *deploymentGroupModel, want deploymentGroupExpectation) error {
	interval, timeout := r.settleInterval, r.settleTimeout
	if interval <= 0 {
		interval = deploymentGroupSettleInterval
	}
	if timeout <= 0 {
		timeout = deploymentGroupSettleTimeout
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	var last []string
	for {
		observed := *model
		dg, diags := r.fetchDeploymentGroup(&observed)
		if diags.HasError() {
			return fmt.Errorf("reading deployment group after the write: %s", diags.Errors()[0].Detail())
		}
		switch {
		case dg == nil:
			last = []string{"the deployment group is not visible yet"}
		case dg.Pool == nil || dg.Pool.Id == nil:
			last = []string{"the deployment group has no pool yet"}
		default:
			if diags := applyDeploymentGroup(&observed, dg); diags.HasError() {
				return fmt.Errorf("reading deployment group after the write: %s", diags.Errors()[0].Detail())
			}
			if last = want.mismatches(observed); len(last) == 0 {
				*model = observed
				return nil
			}
		}

		wait := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			wait.Stop()
			return fmt.Errorf("waiting for the deployment group to reflect the write: %w (last read: %s)", ctx.Err(), strings.Join(last, "; "))
		case <-deadline.C:
			wait.Stop()
			return fmt.Errorf("timed out after %s waiting for the deployment group to reflect the write: %s", timeout, strings.Join(last, "; "))
		case <-wait.C:
		}
	}
}
