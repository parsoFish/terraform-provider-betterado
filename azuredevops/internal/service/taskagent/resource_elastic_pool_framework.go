package taskagent

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ElasticPoolResource)(nil)
	_ resource.ResourceWithConfigure   = (*ElasticPoolResource)(nil)
	_ resource.ResourceWithImportState = (*ElasticPoolResource)(nil)
)

// ElasticPoolResource is the terraform-plugin-framework implementation of betterado_elastic_pool.
type ElasticPoolResource struct {
	client *client.AggregatedClient
	// settleInterval and settleTimeout bound the wait for a read to reflect a
	// write; zero uses elasticPoolSettleInterval / elasticPoolSettleTimeout.
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewElasticPoolResource returns a new resource.Resource for betterado_elastic_pool.
func NewElasticPoolResource() resource.Resource {
	return &ElasticPoolResource{}
}

func (r *ElasticPoolResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_elastic_pool"
}

func (r *ElasticPoolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure DevOps Elastic Pool (VMSS agent pool).",
		Attributes:  elasticPoolResourceAttributes(),
	}
}

func (r *ElasticPoolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

func (r *ElasticPoolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model, cfg elasticPoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := model.validateCapacity(); err != nil {
		resp.Diagnostics.AddError("Invalid elastic pool configuration", err.Error())
		return
	}
	args, err := model.createArgs(cfg)
	if err != nil {
		resp.Diagnostics.AddError("Invalid elastic pool configuration", err.Error())
		return
	}

	created, err := r.client.ElasticClient.CreateElasticPool(r.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error creating elastic pool",
			fmt.Sprintf("creating Elastic Pool: %+v", err))
		return
	}
	if created == nil || created.ElasticPool == nil || created.ElasticPool.PoolId == nil {
		resp.Diagnostics.AddError("Error creating elastic pool", "the service returned no pool id for the new elastic pool")
		return
	}
	poolID := *created.ElasticPool.PoolId
	model.ID = types.StringValue(strconv.Itoa(poolID))
	model.AgentQueueID = elasticPoolCreatedQueueID(created.AgentQueue)
	model.normalizeCreateOnly()
	// The pool exists from here on; keep it in state so a retry replaces it rather than duplicates it.
	keepID := func() { resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), model.ID)...) }

	updateArgs := taskagent.UpdateAgentPoolArgs{PoolId: &poolID, Pool: model.agentPool(cfg)}
	if _, err = r.client.TaskAgentClient.UpdateAgentPool(r.client.Ctx, updateArgs); err != nil {
		resp.Diagnostics.AddError("Error updating agent pool after elastic pool creation",
			fmt.Sprintf("updating agent pool in Azure DevOps: %+v", err))
		keepID()
		return
	}
	if err := r.settle(ctx, &model, newElasticPoolExpectation(model, cfg)); err != nil {
		resp.Diagnostics.AddError("Error reading elastic pool after creation", err.Error())
		keepID()
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ElasticPoolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model elasticPoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.readIntoModel(&model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ElasticPoolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, cfg elasticPoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	// The queue and the create-only flags belong to the pool as created.
	plan.AgentQueueID = state.AgentQueueID
	plan.ProjectID = state.ProjectID
	plan.AuthorizeAllPipelines = state.AuthorizeAllPipelines
	plan.normalizeCreateOnly()

	poolID, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid elastic pool ID",
			fmt.Sprintf("getting Elastic Pool Id: %+v", err))
		return
	}

	if err := plan.validateCapacity(); err != nil {
		resp.Diagnostics.AddError("Invalid elastic pool configuration", err.Error())
		return
	}
	settings, err := plan.updateSettings(cfg)
	if err != nil {
		resp.Diagnostics.AddError("Invalid elastic pool configuration", err.Error())
		return
	}

	if _, err := r.client.ElasticClient.UpdateElasticPool(r.client.Ctx, elastic.UpdateElasticPoolArgs{
		PoolId:              &poolID,
		ElasticPoolSettings: settings,
	}); err != nil {
		resp.Diagnostics.AddError("Error updating elastic pool",
			fmt.Sprintf("updating Elastic Pool in Azure DevOps: %+v", err))
		return
	}

	if _, err := r.client.TaskAgentClient.UpdateAgentPool(r.client.Ctx, taskagent.UpdateAgentPoolArgs{
		PoolId: &poolID,
		Pool:   plan.agentPool(cfg),
	}); err != nil {
		resp.Diagnostics.AddError("Error updating agent pool settings",
			fmt.Sprintf("updating Elastic Pool in Azure DevOps: %+v", err))
		return
	}

	if err := r.settle(ctx, &plan, newElasticPoolExpectation(plan, cfg)); err != nil {
		resp.Diagnostics.AddError("Error reading elastic pool after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ElasticPoolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model elasticPoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	poolID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid elastic pool ID",
			fmt.Sprintf("parse agent pool ID: %+v", err))
		return
	}

	if err := r.client.TaskAgentClient.DeleteAgentPool(r.client.Ctx, taskagent.DeleteAgentPoolArgs{PoolId: &poolID}); err != nil {
		resp.Diagnostics.AddError("Error deleting elastic pool", err.Error())
		return
	}

	// Wait for pool to be fully deleted
	stateConf := &retry.StateChangeConf{
		Pending: []string{"Waiting"},
		Target:  []string{"Synched"},
		Refresh: func() (interface{}, string, error) {
			s := "Waiting"
			ap, err := r.client.TaskAgentClient.GetAgentPool(r.client.Ctx, taskagent.GetAgentPoolArgs{PoolId: &poolID})
			if err != nil {
				if utils.ResponseWasNotFound(err) {
					s = "Synched"
				} else {
					return nil, "", fmt.Errorf("looking up Agent Pool with ID: %+v", err)
				}
			}
			if ap == nil {
				s = "Synched"
			}
			return s, s, nil
		},
		Timeout:                   5 * time.Minute,
		MinTimeout:                3 * time.Second,
		Delay:                     1 * time.Second,
		ContinuousTargetOccurence: 2,
	}
	if _, err := stateConf.WaitForStateContext(r.client.Ctx); err != nil {
		resp.Diagnostics.AddError("Error waiting for elastic pool deletion",
			fmt.Sprintf("waiting for Elastic Pool deleted. %v", err))
	}
}

// ImportState imports a pool by "<pool id>", or by "<project id>/<pool id>" to
// also record the project the pool's queue was created in: the service does not
// say which project that was, so the plain form leaves project_id empty.
func (r *ElasticPoolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, poolID, err := elasticPoolImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	model := elasticPoolModel{ID: types.StringValue(poolID), ProjectID: types.StringValue(projectID)}
	resp.Diagnostics.Append(r.readIntoModel(&model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if model.ID.IsNull() {
		resp.Diagnostics.AddError("Elastic pool not found", fmt.Sprintf("no elastic pool with ID %s", poolID))
		return
	}
	if projectID != "" {
		queueID, err := r.findPoolQueue(projectID, poolID)
		if err != nil {
			resp.Diagnostics.AddError("Error finding the pool's queue", err.Error())
			return
		}
		model.AgentQueueID = queueID
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// findPoolQueue returns the id of the queue of the pool in the project, or null
// when the project has none.
func (r *ElasticPoolResource) findPoolQueue(projectID, poolID string) (types.Int64, error) {
	id, err := strconv.Atoi(poolID)
	if err != nil {
		return types.Int64Null(), fmt.Errorf("parse pool id: %w", err)
	}
	queues, err := r.client.TaskAgentClient.GetAgentQueues(r.client.Ctx, taskagent.GetAgentQueuesArgs{Project: &projectID})
	if err != nil {
		return types.Int64Null(), fmt.Errorf("listing the queues of project %s: %w", projectID, err)
	}
	if queues != nil {
		for _, q := range *queues {
			if q.Pool != nil && q.Pool.Id != nil && *q.Pool.Id == id {
				return int64Ptr(q.Id), nil
			}
		}
	}
	return types.Int64Null(), nil
}

// readIntoModel fetches the elastic pool and agent pool by ID and populates model fields.
// If either is not found (404), model.ID is set to null (triggers removal).
func (r *ElasticPoolResource) readIntoModel(model *elasticPoolModel) diag.Diagnostics {
	var diags diag.Diagnostics

	poolID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid elastic pool ID", fmt.Sprintf("parse Elastic Pool ID: %+v", err))
		return diags
	}

	elasticPool, err := r.client.ElasticClient.GetElasticPool(r.client.Ctx, elastic.GetElasticPoolArgs{
		PoolId: &poolID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			model.ID = types.StringNull()
			return diags
		}
		diags.AddError("Error reading elastic pool",
			fmt.Sprintf("looking up Elastic Pool with ID %d. Error: %v", poolID, err))
		return diags
	}
	if elasticPool == nil {
		model.ID = types.StringNull()
		return diags
	}

	agentPool, err := r.client.TaskAgentClient.GetAgentPool(r.client.Ctx, taskagent.GetAgentPoolArgs{
		PoolId: &poolID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			model.ID = types.StringNull()
			return diags
		}
		diags.AddError("Error reading agent pool",
			fmt.Sprintf("looking up Agent Pool with ID %d. Error: %v", poolID, err))
		return diags
	}
	if agentPool == nil {
		model.ID = types.StringNull()
		return diags
	}

	autoSize, err := lookupAgentPoolAutoSize(r.client.Ctx, r.client.TaskAgentClient, poolID, agentPool)
	if err != nil {
		diags.AddError("Error reading agent pool",
			fmt.Sprintf("looking up auto size of Agent Pool %d: %v", poolID, err))
		return diags
	}

	view, d := flattenElasticPool(elasticPool, agentPool, autoSize)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	prior := model.AutoSize
	model.apply(view)
	if autoSize == nil && !prior.IsUnknown() {
		// The list does not show the pool (yet): keep the value already in the model.
		model.AutoSize = prior
	}
	// project_id, authorize_all_pipelines and agent_queue_id are not returned by the
	// API; the values in the model stand.
	model.normalizeCreateOnly()
	return diags
}
