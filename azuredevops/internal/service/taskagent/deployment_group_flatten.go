package taskagent

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// applyDeploymentGroup stores an API deployment group in the resource model. Every
// attribute it writes is fully known: a field the service omits becomes null, and
// the tag set an empty set. pool_id keeps its prior value when the service sends no
// pool, and reads 0 when there is none to keep.
func applyDeploymentGroup(model *deploymentGroupModel, dg *taskagent.DeploymentGroup) diag.Diagnostics {
	var diags diag.Diagnostics

	model.Name = types.StringValue(converter.ToString(dg.Name, ""))
	model.Description = types.StringValue(converter.ToString(dg.Description, ""))
	model.MachineCount = types.Int64Value(int64(converter.ToInt(dg.MachineCount, 0)))

	tags := []attr.Value{}
	if dg.MachineTags != nil {
		for _, tag := range *dg.MachineTags {
			tags = append(tags, types.StringValue(tag))
		}
	}
	tagSet, d := types.SetValue(types.StringType, tags)
	diags.Append(d...)
	model.MachineTags = tagSet

	model.ProjectName = types.StringNull()
	if dg.Project != nil && dg.Project.Name != nil {
		model.ProjectName = types.StringValue(*dg.Project.Name)
	}

	pool := flattenQueuePool(dg.Pool)
	if !pool.ID.IsNull() {
		model.PoolID = pool.ID
	} else if model.PoolID.IsNull() || model.PoolID.IsUnknown() {
		model.PoolID = types.Int64Value(0)
	}
	model.PoolName = pool.Name
	model.PoolIsHosted = pool.IsHosted
	model.PoolIsLegacy = pool.IsLegacy
	model.PoolType = pool.PoolType
	model.PoolOptions = pool.Options
	model.PoolScope = pool.Scope
	model.PoolSize = pool.Size

	return diags
}

// deploymentGroupWritten returns what the service echoed for a written value, or the
// value that was sent when the echo omits it.
func deploymentGroupWritten(echo *string, sent string) string {
	if echo != nil {
		return *echo
	}
	return sent
}
