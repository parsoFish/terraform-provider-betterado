package taskagent

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

// elasticPoolView is an elastic pool and its backing agent pool as Terraform
// values, shared by the resource and the data source. A field the service does
// not report is null.
type elasticPoolView struct {
	Name                 types.String
	AzureResourceID      types.String
	ServiceEndpointID    types.String
	ServiceEndpointScope types.String
	DesiredIdle          types.Int64
	MaxCapacity          types.Int64
	RecycleAfterEachUse  types.Bool
	AgentInteractiveUI   types.Bool
	TimeToLiveMinutes    types.Int64
	AutoProvision        types.Bool
	AutoUpdate           types.Bool
	OsType               types.String
	MaxSavedNodeCount    types.Int64
	OrchestrationType    types.String
	DesiredSize          types.Int64
	OfflineSince         types.String
	SizingAttempts       types.Int64
	State                types.String
	Backing              agentPoolComputed
}

// flattenElasticPool converts the elastic pool and its backing agent pool.
// autoSize is the backing pool's autoSize flag, which the single-pool GET never
// returns (see lookupAgentPoolAutoSize); nil when the service does not report it.
func flattenElasticPool(ep *elastic.ElasticPool, pool *taskagent.TaskAgentPool, autoSize *bool) (elasticPoolView, diag.Diagnostics) {
	v := elasticPoolView{
		Name:                 stringPtr(pool.Name),
		AzureResourceID:      stringPtr(ep.AzureId),
		ServiceEndpointID:    types.StringNull(),
		ServiceEndpointScope: types.StringNull(),
		DesiredIdle:          int64Ptr(ep.DesiredIdle),
		MaxCapacity:          int64Ptr(ep.MaxCapacity),
		RecycleAfterEachUse:  boolPtr(ep.RecycleAfterEachUse),
		AgentInteractiveUI:   boolPtr(ep.AgentInteractiveUI),
		TimeToLiveMinutes:    int64Ptr(ep.TimeToLiveMinutes),
		AutoProvision:        boolPtr(pool.AutoProvision),
		AutoUpdate:           boolPtr(pool.AutoUpdate),
		OsType:               types.StringNull(),
		MaxSavedNodeCount:    int64Ptr(ep.MaxSavedNodeCount),
		OrchestrationType:    types.StringNull(),
		DesiredSize:          int64Ptr(ep.DesiredSize),
		OfflineSince:         elasticPoolTime(ep.OfflineSince),
		SizingAttempts:       int64Ptr(ep.SizingAttempts),
		State:                types.StringNull(),
	}
	if ep.ServiceEndpointId != nil {
		v.ServiceEndpointID = types.StringValue(ep.ServiceEndpointId.String())
	}
	if ep.ServiceEndpointScope != nil {
		v.ServiceEndpointScope = types.StringValue(ep.ServiceEndpointScope.String())
	}
	if ep.OsType != nil {
		v.OsType = types.StringValue(string(*ep.OsType))
	}
	if ep.OrchestrationType != nil {
		v.OrchestrationType = types.StringValue(string(*ep.OrchestrationType))
	}
	if ep.State != nil {
		v.State = types.StringValue(string(*ep.State))
	}

	resolved := *pool
	resolved.AutoSize = autoSize
	backing, diags := flattenAgentPoolComputed(&resolved)
	v.Backing = backing
	return v, diags
}

// elasticPoolTime renders a timestamp as RFC 3339; the service's zero time and a
// missing one are both null.
func elasticPoolTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// elasticPoolCreatedQueueID returns the id of the queue the service created in
// the project given at creation, or null when none was created.
func elasticPoolCreatedQueueID(queue *elastic.TaskAgentQueue) types.Int64 {
	if queue == nil {
		return types.Int64Null()
	}
	return int64Ptr(queue.Id)
}
