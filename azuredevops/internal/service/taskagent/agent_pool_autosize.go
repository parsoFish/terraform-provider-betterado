package taskagent

import (
	"context"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

// lookupAgentPoolAutoSize returns the pool's autoSize flag, or nil when the
// service does not report it. The single-pool GET never returns autoSize
// (always null); only the pool list does, so when the GET result lacks it the
// pool is looked up by name in the list and matched by id.
func lookupAgentPoolAutoSize(ctx context.Context, c taskagent.Client, poolID int, pool *taskagent.TaskAgentPool) (*bool, error) {
	if pool.AutoSize != nil {
		return pool.AutoSize, nil
	}
	pools, err := c.GetAgentPools(ctx, taskagent.GetAgentPoolsArgs{PoolName: pool.Name})
	if err != nil {
		return nil, err
	}
	if pools != nil {
		for _, p := range *pools {
			if p.Id != nil && *p.Id == poolID && p.AutoSize != nil {
				return p.AutoSize, nil
			}
		}
	}
	return nil, nil
}
