package taskagent

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

// queuePoolValues is the read-only view of the agent pool a queue points at
// (TaskAgentQueue.Pool). It is shared by the resource and the data source so the
// two expose exactly the same pool_* attributes.
type queuePoolValues struct {
	ID       types.Int64
	Name     types.String
	IsHosted types.Bool
	IsLegacy types.Bool
	PoolType types.String
	Options  types.String
	Scope    types.String
	Size     types.Int64
}

// flattenQueuePool converts the embedded pool reference of a queue into Terraform
// values. Every field the service omits becomes null (never unknown), so a state
// written from it is always fully known.
func flattenQueuePool(pool *taskagent.TaskAgentPoolReference) queuePoolValues {
	out := queuePoolValues{
		ID:       types.Int64Null(),
		Name:     types.StringNull(),
		IsHosted: types.BoolNull(),
		IsLegacy: types.BoolNull(),
		PoolType: types.StringNull(),
		Options:  types.StringNull(),
		Scope:    types.StringNull(),
		Size:     types.Int64Null(),
	}
	if pool == nil {
		return out
	}
	if pool.Id != nil {
		out.ID = types.Int64Value(int64(*pool.Id))
	}
	if pool.Name != nil {
		out.Name = types.StringValue(*pool.Name)
	}
	if pool.IsHosted != nil {
		out.IsHosted = types.BoolValue(*pool.IsHosted)
	}
	if pool.IsLegacy != nil {
		out.IsLegacy = types.BoolValue(*pool.IsLegacy)
	}
	if pool.PoolType != nil {
		out.PoolType = types.StringValue(string(*pool.PoolType))
	}
	if pool.Options != nil {
		out.Options = types.StringValue(string(*pool.Options))
	}
	if pool.Scope != nil {
		out.Scope = types.StringValue(pool.Scope.String())
	}
	if pool.Size != nil {
		out.Size = types.Int64Value(int64(*pool.Size))
	}
	return out
}
