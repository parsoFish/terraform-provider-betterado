package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

// The service is eventually consistent after a write: a read straight after a
// tag write can still serve the old tags for a few seconds. State is only set
// from a read that carries the written tags.
const (
	deploymentTargetSettleInterval = 2 * time.Second
	deploymentTargetSettleTimeout  = 2 * time.Minute
)

// settleTags reads the target until it carries the written tags. The wait is
// bounded, stops with ctx and ends in an error naming the tags last read. A
// read error is returned at once.
func (r *DeploymentTargetResource) settleTags(ctx context.Context, plan deploymentTargetModel, want []string) (*taskagent.DeploymentMachine, error) {
	interval, timeout := r.settleInterval, r.settleTimeout
	if interval <= 0 {
		interval = deploymentTargetSettleInterval
	}
	if timeout <= 0 {
		timeout = deploymentTargetSettleTimeout
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	var last []string
	for {
		machine, err := r.getTarget(ctx, plan)
		if err != nil {
			return nil, fmt.Errorf("reading deployment target %d after the tag write: %w", plan.TargetID.ValueInt64(), err)
		}
		last = deploymentTargetTagList(machine)
		if deploymentTargetSameTags(want, last) {
			return machine, nil
		}

		wait := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			wait.Stop()
			return nil, fmt.Errorf("waiting for the deployment target to reflect its tags: %w (last read: [%s])", ctx.Err(), strings.Join(last, ", "))
		case <-deadline.C:
			wait.Stop()
			return nil, fmt.Errorf("timed out after %s waiting for the deployment target to reflect tags [%s]; last read: [%s]",
				timeout, strings.Join(want, ", "), strings.Join(last, ", "))
		case <-wait.C:
		}
	}
}
