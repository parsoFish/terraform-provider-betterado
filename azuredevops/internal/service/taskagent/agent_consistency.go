package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The service is eventually consistent after a write: the agent GET can serve
// the old values for a few seconds. State is only set from a read that
// reflects what was written.
const ()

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

// settle reads the agent until the read reflects the expectation, then stores
// that read in model. The wait is bounded, stops with ctx and ends in an error
// naming what never reflected the write. A read error is returned at once.
func (r *AgentResource) settle(ctx context.Context, model *poolAgentModel, want poolAgentExpectation) error {
	err := retry.UntilDiff(ctx, retry.Options{
		What:     "the agent to reflect the write",
		Timeout:  retry.Or(r.settleTimeout, poolAgentSettleTimeout),
		Interval: r.settleInterval,
	}, func(ctx context.Context) (string, error) {
		observed := *model
		gone, diags := r.readIntoModel(ctx, &observed)
		if diags.HasError() {
			return "", fmt.Errorf("reading agent after the write: %s", diags.Errors()[0].Detail())
		}
		if gone {
			return "the agent is not visible yet", nil
		}
		if mismatches := want.mismatches(observed); len(mismatches) > 0 {
			return strings.Join(mismatches, "; "), nil
		}
		*model = observed
		return "", nil
	})
	return err
}

// poolAgentSettleTimeout bounds the wait for an agent to reflect a write.
const poolAgentSettleTimeout = 2 * time.Minute
