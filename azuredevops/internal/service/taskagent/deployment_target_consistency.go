package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The service is eventually consistent after a write: a read straight after a
// tag write can still serve the old tags for a few seconds. State is only set
// from a read that carries the written tags.
const ()

// settleTags reads the target until it carries the written tags. The wait is
// bounded, stops with ctx and ends in an error naming the tags last read. A
// read error is returned at once.
func (r *DeploymentTargetResource) settleTags(ctx context.Context, plan deploymentTargetModel, want []string) (*taskagent.DeploymentMachine, error) {
	return retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("the deployment target to reflect tags [%s]", strings.Join(want, ", ")),
		Timeout:  retry.Or(r.settleTimeout, deploymentTargetSettleTimeout),
		Interval: r.settleInterval,
	}, func(ctx context.Context) (*taskagent.DeploymentMachine, bool, error) {
		machine, err := r.getTarget(ctx, plan)
		if err != nil {
			return nil, false, fmt.Errorf("reading deployment target %d after the tag write: %w", plan.TargetID.ValueInt64(), err)
		}
		return machine, deploymentTargetSameTags(want, deploymentTargetTagList(machine)), nil
	})
}

// deploymentTargetSettleTimeout bounds the wait for a deployment target to reflect its tags.
const deploymentTargetSettleTimeout = 2 * time.Minute
