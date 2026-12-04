package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The service is eventually consistent after a write: the pool GET, the pool
// list that reports autoSize and the metadata route are separately indexed and
// can each serve the old value for a few seconds. State is therefore only set
// from a read that reflects what was written.
const (
	agentPoolSettleInterval = 2 * time.Second
	agentPoolSettleTimeout  = 2 * time.Minute
)

// agentPoolExpectation is what a write put in place: only the values the plan
// knows are expected back.
type agentPoolExpectation struct {
	name     types.String
	options  types.String
	autoSize types.Bool
	metadata types.String
}

func expectationFromPlan(plan agentPoolModel) agentPoolExpectation {
	return agentPoolExpectation{
		name:     plan.Name,
		options:  plan.Options,
		autoSize: plan.AutoSize,
		metadata: plan.Metadata,
	}
}

// mismatches names every written attribute the read does not reflect yet.
func (e agentPoolExpectation) mismatches(got agentPoolModel) []string {
	var out []string
	if known(e.name.IsNull(), e.name.IsUnknown()) && e.name.ValueString() != got.Name.ValueString() {
		out = append(out, fmt.Sprintf("name is %q, want %q", got.Name.ValueString(), e.name.ValueString()))
	}
	if known(e.options.IsNull(), e.options.IsUnknown()) && e.options.ValueString() != got.Options.ValueString() {
		out = append(out, fmt.Sprintf("options is %q, want %q", got.Options.ValueString(), e.options.ValueString()))
	}
	if known(e.autoSize.IsNull(), e.autoSize.IsUnknown()) && !e.autoSize.Equal(got.AutoSize) {
		out = append(out, fmt.Sprintf("auto_size is %s, want %s", got.AutoSize, e.autoSize))
	}
	// A pool without metadata reads as empty, whether configured null or "".
	if !e.metadata.IsUnknown() && e.metadata.ValueString() != got.Metadata.ValueString() {
		out = append(out, fmt.Sprintf("metadata is %q, want %q", got.Metadata.ValueString(), e.metadata.ValueString()))
	}
	return out
}

// settle reads the pool until the read reflects the expectation, then stores
// that read in model. The wait is bounded, stops with ctx and ends in an error
// naming what never reflected the write. A read error other than a not-yet
// visible pool is returned at once.
func (r *AgentPoolResource) settle(ctx context.Context, model *agentPoolModel, want agentPoolExpectation) error {
	interval, timeout := r.settleInterval, r.settleTimeout
	if interval <= 0 {
		interval = agentPoolSettleInterval
	}
	if timeout <= 0 {
		timeout = agentPoolSettleTimeout
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	var last []string
	for {
		observed := *model
		// Read auto_size from the service only: the prior value would hide a stale list.
		observed.AutoSize = types.BoolUnknown()
		if diags := r.readIntoModel(&observed); diags.HasError() {
			return fmt.Errorf("reading agent pool after the write: %s", diags.Errors()[0].Detail())
		}
		if observed.ID.IsNull() {
			last = []string{"the pool is not visible yet"}
		} else if last = want.mismatches(observed); len(last) == 0 {
			*model = observed
			return nil
		}

		wait := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			wait.Stop()
			return fmt.Errorf("waiting for the agent pool to reflect the write: %w (last read: %s)", ctx.Err(), strings.Join(last, "; "))
		case <-deadline.C:
			wait.Stop()
			return fmt.Errorf("timed out after %s waiting for the agent pool to reflect the write: %s", timeout, strings.Join(last, "; "))
		case <-wait.C:
		}
	}
}
