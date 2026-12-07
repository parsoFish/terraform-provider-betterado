package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The service is eventually consistent after a write: the agent GET can serve
// the old values for a few seconds. State is only set from a read that
// reflects what was written.
const (
	poolAgentSettleInterval = 2 * time.Second
	poolAgentSettleTimeout  = 2 * time.Minute
)

// poolAgentExpectation is what a write put in place: only the values the plan
// knows are expected back.
type poolAgentExpectation struct {
	name           types.String
	enabled        types.Bool
	maxParallelism types.Int64
	version        types.String
	osDescription  types.String
	userCaps       types.Map
	systemCaps     types.Map
}

func poolAgentExpectationFromPlan(plan poolAgentModel) poolAgentExpectation {
	return poolAgentExpectation{
		name:           plan.Name,
		enabled:        plan.Enabled,
		maxParallelism: plan.MaxParallelism,
		version:        plan.Version,
		osDescription:  plan.OsDescription,
		userCaps:       plan.UserCapabilities,
		systemCaps:     plan.SystemCapabilities,
	}
}

// mismatches names every written attribute the read does not reflect yet.
func (e poolAgentExpectation) mismatches(got poolAgentModel) []string {
	var out []string
	if known(e.name.IsNull(), e.name.IsUnknown()) && !e.name.Equal(got.Name) {
		out = append(out, fmt.Sprintf("name is %s, want %s", got.Name, e.name))
	}
	if known(e.enabled.IsNull(), e.enabled.IsUnknown()) && !e.enabled.Equal(got.Enabled) {
		out = append(out, fmt.Sprintf("enabled is %s, want %s", got.Enabled, e.enabled))
	}
	if known(e.maxParallelism.IsNull(), e.maxParallelism.IsUnknown()) && !e.maxParallelism.Equal(got.MaxParallelism) {
		out = append(out, fmt.Sprintf("max_parallelism is %s, want %s", got.MaxParallelism, e.maxParallelism))
	}
	if known(e.version.IsNull(), e.version.IsUnknown()) && !e.version.Equal(got.Version) {
		out = append(out, fmt.Sprintf("version is %s, want %s", got.Version, e.version))
	}
	if known(e.osDescription.IsNull(), e.osDescription.IsUnknown()) && !e.osDescription.Equal(got.OsDescription) {
		out = append(out, fmt.Sprintf("os_description is %s, want %s", got.OsDescription, e.osDescription))
	}
	if known(e.userCaps.IsNull(), e.userCaps.IsUnknown()) && !e.userCaps.Equal(got.UserCapabilities) {
		out = append(out, fmt.Sprintf("user_capabilities is %s, want %s", got.UserCapabilities, e.userCaps))
	}
	if known(e.systemCaps.IsNull(), e.systemCaps.IsUnknown()) && !e.systemCaps.Equal(got.SystemCapabilities) {
		out = append(out, fmt.Sprintf("system_capabilities is %s, want %s", got.SystemCapabilities, e.systemCaps))
	}
	return out
}

func (r *AgentResource) intervals() (time.Duration, time.Duration) {
	interval, timeout := r.settleInterval, r.settleTimeout
	if interval <= 0 {
		interval = poolAgentSettleInterval
	}
	if timeout <= 0 {
		timeout = poolAgentSettleTimeout
	}
	return interval, timeout
}

// settle reads the agent until the read reflects the expectation, then stores
// that read in model. The wait is bounded, stops with ctx and ends in an error
// naming what never reflected the write. A read error is returned at once.
func (r *AgentResource) settle(ctx context.Context, model *poolAgentModel, want poolAgentExpectation) error {
	interval, timeout := r.intervals()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	var last []string
	for {
		observed := *model
		gone, diags := r.readIntoModel(ctx, &observed)
		if diags.HasError() {
			return fmt.Errorf("reading agent after the write: %s", diags.Errors()[0].Detail())
		}
		if gone {
			last = []string{"the agent is not visible yet"}
		} else if last = want.mismatches(observed); len(last) == 0 {
			*model = observed
			return nil
		}

		wait := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			wait.Stop()
			return fmt.Errorf("waiting for the agent to reflect the write: %w (last read: %s)", ctx.Err(), strings.Join(last, "; "))
		case <-deadline.C:
			wait.Stop()
			return fmt.Errorf("timed out after %s waiting for the agent to reflect the write: %s", timeout, strings.Join(last, "; "))
		case <-wait.C:
		}
	}
}
