package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The service is eventually consistent after a write: the pool GET, the pool
// list that reports autoSize and the metadata route are separately indexed and
// can each serve the old value for a few seconds. State is therefore only set
// from a read that reflects what was written.
const ()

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
	return retry.UntilDiff(ctx, retry.Options{
		What:     "the agent pool to reflect the write",
		Timeout:  retry.Or(r.settleTimeout, agentPoolSettleTimeout),
		Interval: r.settleInterval,
	}, func(context.Context) (string, error) {
		observed := *model
		// Read auto_size from the service only: the prior value would hide a stale list.
		observed.AutoSize = types.BoolUnknown()
		if diags := r.readIntoModel(ctx, &observed); diags.HasError() {
			return "", fmt.Errorf("reading agent pool after the write: %s", diags.Errors()[0].Detail())
		}
		if observed.ID.IsNull() {
			return "the pool is not visible yet", nil
		}
		if mismatches := want.mismatches(observed); len(mismatches) > 0 {
			return strings.Join(mismatches, "; "), nil
		}
		*model = observed
		return "", nil
	})
}

// waitForAgentPoolGone polls until the service stops serving the pool (an agent pool
// and an elastic pool are the same route). Two reads in a row must say it is gone.
func waitForAgentPoolGone(ctx context.Context, c *client.AggregatedClient, poolID int) error {
	return retry.UntilGone(ctx, retry.Options{
		What:    fmt.Sprintf("agent pool %d to be deleted", poolID),
		Timeout: agentPoolSyncTimeout,
		Stable:  2,
	}, func(ctx context.Context) (bool, error) {
		ap, err := c.TaskAgentClient.GetAgentPool(ctx, taskagent.GetAgentPoolArgs{PoolId: &poolID})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return false, nil
			}
			return false, fmt.Errorf("looking up Agent Pool with ID: %+v", err)
		}
		return ap != nil, nil
	})
}

// agentPoolSettleTimeout bounds the wait for an agent pool to reflect a write.
const agentPoolSettleTimeout = 2 * time.Minute

// agentPoolSyncTimeout bounds how long a pool update or delete waits for the service to show it.
const agentPoolSyncTimeout = 5 * time.Minute
