package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*AgentCloudResource)(nil)
	_ resource.ResourceWithConfigure   = (*AgentCloudResource)(nil)
	_ resource.ResourceWithImportState = (*AgentCloudResource)(nil)
)

// agentCloudSharedSecretMinLength is the shortest shared secret the service accepts.
const agentCloudSharedSecretMinLength = 16

// AgentCloudResource is the terraform-plugin-framework implementation of betterado_agent_cloud.
type AgentCloudResource struct {
	client *client.AggregatedClient
	// deleteInterval and deleteTimeout bound the wait for a deleted cloud to
	// stop being served; zero uses the agentCloudDelete* constants.
	deleteInterval time.Duration
	deleteTimeout  time.Duration
	// settleInterval and settleTimeout bound the wait for an update to show in
	// a read; zero uses the default pause and agentCloudSettleTimeout.
	settleInterval time.Duration
	settleTimeout  time.Duration
}

// NewAgentCloudResource returns a new resource.Resource for betterado_agent_cloud.
func NewAgentCloudResource() resource.Resource {
	return &AgentCloudResource{}
}

// agentCloudModel is the Terraform state model for betterado_agent_cloud.
type agentCloudModel struct {
	ID                            types.String `tfsdk:"id"`
	AgentCloudID                  types.Int64  `tfsdk:"agent_cloud_id"`
	Name                          types.String `tfsdk:"name"`
	Type                          types.String `tfsdk:"type"`
	AcquireAgentEndpoint          types.String `tfsdk:"acquire_agent_endpoint"`
	ReleaseAgentEndpoint          types.String `tfsdk:"release_agent_endpoint"`
	GetAgentDefinitionEndpoint    types.String `tfsdk:"get_agent_definition_endpoint"`
	GetAgentRequestStatusEndpoint types.String `tfsdk:"get_agent_request_status_endpoint"`
	GetAccountParallelismEndpoint types.String `tfsdk:"get_account_parallelism_endpoint"`
	AcquisitionTimeout            types.Int64  `tfsdk:"acquisition_timeout"`
	MaxParallelism                types.Int64  `tfsdk:"max_parallelism"`
	SharedSecret                  types.String `tfsdk:"shared_secret"`
	Internal                      types.Bool   `tfsdk:"internal"`
}

func (r *AgentCloudResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_agent_cloud"
}

// agentCloudEndpointAttribute is an optional endpoint URL of the cloud provider.
// The service ignores an empty value, so an endpoint that was set cannot be
// cleared: it keeps its value when it is removed from the configuration.
func agentCloudEndpointAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional: true,
		Computed: true,
		Description: description + " The service cannot clear an endpoint once set: " +
			"removing it from the configuration keeps the current value.",
		Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
		},
	}
}

func (r *AgentCloudResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure DevOps agent cloud: a provider that supplies agents on demand to the agent pools linked to it " +
			"(`agent_cloud_id` of `betterado_agent_pool`). The cloud's `type` must be one the organisation offers, which are " +
			"contributed by installed extensions. Import by the integer `agent_cloud_id` or by the UUID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The UUID of the agent cloud.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"agent_cloud_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The integer id of the agent cloud, the value an agent pool's `agent_cloud_id` refers to.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the agent cloud.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "The agent cloud type, as offered by the organisation. Changing it forces a new agent cloud.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"acquire_agent_endpoint": agentCloudEndpointAttribute(
				"The endpoint the service calls to acquire a new agent from the cloud.",
			),
			"release_agent_endpoint": agentCloudEndpointAttribute(
				"The endpoint the service calls to release an agent back to the cloud.",
			),
			"get_agent_definition_endpoint": agentCloudEndpointAttribute(
				"The endpoint that returns the agent definitions the cloud can provide.",
			),
			"get_agent_request_status_endpoint": agentCloudEndpointAttribute(
				"The endpoint that returns the status of an agent request.",
			),
			"get_account_parallelism_endpoint": agentCloudEndpointAttribute(
				"The endpoint that returns the parallelism available to the account.",
			),
			"acquisition_timeout": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "How long the service waits for the cloud to acquire an agent. The service chooses the value when it is not set.",
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"max_parallelism": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The maximum number of agents the cloud may run in parallel. The service chooses the value when it is not set.",
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"shared_secret": schema.StringAttribute{
				Required:  true,
				Sensitive: true,
				Description: "The secret the service uses to authenticate to the cloud's endpoints, at least 16 characters. " +
					"The service never returns it, so it is not read back: it is kept as configured and an import leaves it unset.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(agentCloudSharedSecretMinLength)},
			},
			"internal": schema.BoolAttribute{
				Computed:    true,
				Description: "True for a platform cloud that is not user-manageable.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *AgentCloudResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// agentCloudExpand builds the request body from the plan; an attribute the
// plan leaves null or unknown is not sent.
func agentCloudExpand(plan agentCloudModel) *taskagent.TaskAgentCloud {
	name, cloudType := plan.Name.ValueString(), plan.Type.ValueString()
	return &taskagent.TaskAgentCloud{
		Name:                          &name,
		Type:                          &cloudType,
		AcquireAgentEndpoint:          agentCloudSetString(plan.AcquireAgentEndpoint),
		ReleaseAgentEndpoint:          agentCloudSetString(plan.ReleaseAgentEndpoint),
		GetAgentDefinitionEndpoint:    agentCloudSetString(plan.GetAgentDefinitionEndpoint),
		GetAgentRequestStatusEndpoint: agentCloudSetString(plan.GetAgentRequestStatusEndpoint),
		GetAccountParallelismEndpoint: agentCloudSetString(plan.GetAccountParallelismEndpoint),
		AcquisitionTimeout:            agentCloudSetInt(plan.AcquisitionTimeout),
		MaxParallelism:                agentCloudSetInt(plan.MaxParallelism),
		SharedSecret:                  agentCloudSetString(plan.SharedSecret),
	}
}

// agentCloudResolveUnknowns replaces every attribute the plan left unknown
// with what the service reported, or null when it reported nothing.
func agentCloudResolveUnknowns(plan agentCloudModel, flat agentCloudFlat) agentCloudModel {
	out := plan
	out.AcquireAgentEndpoint = agentCloudKnown(plan.AcquireAgentEndpoint, flat.acquireAgentEndpoint)
	out.ReleaseAgentEndpoint = agentCloudKnown(plan.ReleaseAgentEndpoint, flat.releaseAgentEndpoint)
	out.GetAgentDefinitionEndpoint = agentCloudKnown(plan.GetAgentDefinitionEndpoint, flat.getAgentDefinitionEndpoint)
	out.GetAgentRequestStatusEndpoint = agentCloudKnown(plan.GetAgentRequestStatusEndpoint, flat.getAgentRequestStatusEndpoint)
	out.GetAccountParallelismEndpoint = agentCloudKnown(plan.GetAccountParallelismEndpoint, flat.getAccountParallelismEndpoint)
	out.AcquisitionTimeout = agentCloudKnown(plan.AcquisitionTimeout, flat.acquisitionTimeout)
	out.MaxParallelism = agentCloudKnown(plan.MaxParallelism, flat.maxParallelism)
	return out
}

// agentCloudStateAfterCreate builds the state of a create from the plan and
// the write's own response, never from a read issued after the write (the
// service is eventually consistent). Every configured attribute is the planned
// value; the attributes the service decides come from the response.
func agentCloudStateAfterCreate(plan agentCloudModel, written *taskagent.TaskAgentCloud) (agentCloudModel, error) {
	if written == nil || written.AgentCloudId == nil || written.Id == nil {
		return agentCloudModel{}, fmt.Errorf("the service did not return the id of the agent cloud")
	}
	flat := agentCloudFlatten(written)
	state := agentCloudResolveUnknowns(plan, flat)
	state.ID = flat.id
	state.AgentCloudID = flat.agentCloudID
	state.Internal = flat.internal
	return state, nil
}

func (r *AgentCloudResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan agentCloudModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	written, err := r.client.TaskAgentClient.AddAgentCloud(ctx, taskagent.AddAgentCloudArgs{
		AgentCloud: agentCloudExpand(plan),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating agent cloud", fmt.Sprintf("creating agent cloud %q: %v", plan.Name.ValueString(), err))
		return
	}
	state, err := agentCloudStateAfterCreate(plan, written)
	if err != nil {
		resp.Diagnostics.AddError("Error creating agent cloud", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AgentCloudResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state agentCloudModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if state.AgentCloudID.IsNull() || state.AgentCloudID.IsUnknown() {
		resp.Diagnostics.AddError("Invalid agent cloud state", "agent_cloud_id is not set in the state")
		return
	}
	id := int(state.AgentCloudID.ValueInt64())

	cloud, err := agentCloudGet(ctx, r.client.TaskAgentClient, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading agent cloud", fmt.Sprintf("reading agent cloud %d: %v", id, err))
		return
	}
	if cloud == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state = agentCloudApplyRead(state, cloud)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// agentCloudApplyRead overlays what the service reports on a model. The shared
// secret is never returned and stays as it was.
func agentCloudApplyRead(model agentCloudModel, cloud *taskagent.TaskAgentCloud) agentCloudModel {
	flat := agentCloudFlatten(cloud)
	out := model
	out.ID = flat.id
	out.AgentCloudID = flat.agentCloudID
	out.Name = flat.name
	out.Type = flat.cloudType
	out.Internal = flat.internal
	out.AcquireAgentEndpoint = flat.acquireAgentEndpoint
	out.ReleaseAgentEndpoint = flat.releaseAgentEndpoint
	out.GetAgentDefinitionEndpoint = flat.getAgentDefinitionEndpoint
	out.GetAgentRequestStatusEndpoint = flat.getAgentRequestStatusEndpoint
	out.GetAccountParallelismEndpoint = flat.getAccountParallelismEndpoint
	out.AcquisitionTimeout = flat.acquisitionTimeout
	out.MaxParallelism = flat.maxParallelism
	return out
}

// agentCloudFieldsChanged reports whether an update changes anything but the
// shared secret.
func agentCloudFieldsChanged(plan, prior agentCloudModel) bool {
	// An unknown planned value is one the service chooses: not a change.
	changedString := func(planned, stored types.String) bool {
		return !planned.IsUnknown() && !planned.Equal(stored)
	}
	changedInt := func(planned, stored types.Int64) bool {
		return !planned.IsUnknown() && !planned.Equal(stored)
	}
	return changedString(plan.Name, prior.Name) ||
		changedString(plan.AcquireAgentEndpoint, prior.AcquireAgentEndpoint) ||
		changedString(plan.ReleaseAgentEndpoint, prior.ReleaseAgentEndpoint) ||
		changedString(plan.GetAgentDefinitionEndpoint, prior.GetAgentDefinitionEndpoint) ||
		changedString(plan.GetAgentRequestStatusEndpoint, prior.GetAgentRequestStatusEndpoint) ||
		changedString(plan.GetAccountParallelismEndpoint, prior.GetAccountParallelismEndpoint) ||
		changedInt(plan.AcquisitionTimeout, prior.AcquisitionTimeout) ||
		changedInt(plan.MaxParallelism, prior.MaxParallelism)
}

// Update writes the changed fields and the changed shared secret in two
// requests: the service refuses a secret sent together with other fields.
func (r *AgentCloudResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior agentCloudModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if prior.AgentCloudID.IsNull() || prior.AgentCloudID.IsUnknown() {
		resp.Diagnostics.AddError("Invalid agent cloud state", "agent_cloud_id is not set in the state")
		return
	}
	id := int(prior.AgentCloudID.ValueInt64())

	var written *taskagent.TaskAgentCloud
	if agentCloudFieldsChanged(plan, prior) {
		body := agentCloudExpand(plan)
		body.SharedSecret = nil
		var err error
		written, err = r.client.TaskAgentClient.UpdateAgentCloud(ctx, taskagent.UpdateAgentCloudArgs{
			AgentCloudId: &id,
			UpdatedCloud: body,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error updating agent cloud", fmt.Sprintf("updating agent cloud %d: %v", id, err))
			return
		}
	}
	if !plan.SharedSecret.Equal(prior.SharedSecret) {
		_, err := r.client.TaskAgentClient.UpdateAgentCloud(ctx, taskagent.UpdateAgentCloudArgs{
			AgentCloudId: &id,
			UpdatedCloud: &taskagent.TaskAgentCloud{SharedSecret: agentCloudSetString(plan.SharedSecret)},
		})
		if err != nil {
			resp.Diagnostics.AddError("Error updating the shared secret of the agent cloud",
				fmt.Sprintf("updating the shared secret of agent cloud %d: %v", id, err))
			return
		}
	}

	// What the plan leaves unknown (the state it would be copied from is null)
	// comes from the fields request's answer, or is null.
	var flat agentCloudFlat
	if written != nil {
		flat = agentCloudFlatten(written)
	} else {
		flat = agentCloudFlat{
			acquireAgentEndpoint: types.StringNull(), releaseAgentEndpoint: types.StringNull(),
			getAgentDefinitionEndpoint: types.StringNull(), getAgentRequestStatusEndpoint: types.StringNull(),
			getAccountParallelismEndpoint: types.StringNull(), acquisitionTimeout: types.Int64Null(), maxParallelism: types.Int64Null(),
		}
	}
	state := agentCloudResolveUnknowns(plan, flat)
	// The service is eventually consistent: a refresh straight after this
	// update can be answered by a replica that still has the old values and
	// plan the update again. Return only once reads show what was written.
	if agentCloudFieldsChanged(plan, prior) {
		if err := r.waitShows(ctx, id, state); err != nil {
			resp.Diagnostics.AddError("Error waiting for the agent cloud update", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AgentCloudResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state agentCloudModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.Internal.ValueBool() {
		resp.Diagnostics.AddError("Cannot delete an internal agent cloud",
			fmt.Sprintf("agent cloud %q is a platform cloud and is not user-manageable", state.Name.ValueString()))
		return
	}
	id := int(state.AgentCloudID.ValueInt64())

	if _, err := r.client.TaskAgentClient.DeleteAgentCloud(ctx, taskagent.DeleteAgentCloudArgs{AgentCloudId: &id}); err != nil {
		if agentCloudGone(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting agent cloud", fmt.Sprintf("deleting agent cloud %d: %v", id, err))
		return
	}
	if err := r.waitGone(ctx, id); err != nil {
		resp.Diagnostics.AddError("Error waiting for agent cloud deletion", err.Error())
	}
}

// waitGone reads the cloud until the service stops serving it: after a delete
// the old object can be returned for a few seconds.
func (r *AgentCloudResource) waitGone(ctx context.Context, id int) error {
	err := retry.UntilGone(ctx, retry.Options{
		What:     fmt.Sprintf("agent cloud %d to disappear", id),
		Timeout:  retry.Or(r.deleteTimeout, agentCloudDeleteTimeout),
		Interval: r.deleteInterval,
	}, func(ctx context.Context) (bool, error) {
		cloud, err := agentCloudGet(ctx, r.client.TaskAgentClient, id)
		if err != nil {
			return false, fmt.Errorf("reading agent cloud %d after the delete: %w", id, err)
		}
		return cloud != nil, nil
	})
	return retry.Describe(err, func(timeout *retry.TimeoutError) string {
		return fmt.Sprintf("agent cloud %d was still served %s after the delete", id, timeout.Timeout)
	})
}

// waitShows reads the cloud until two reads in a row show every value the
// state holds for the fields a write sets. The shared secret is never returned
// and is not compared.
func (r *AgentCloudResource) waitShows(ctx context.Context, id int, want agentCloudModel) error {
	err := retry.UntilDiff(ctx, retry.Options{
		What:     fmt.Sprintf("agent cloud %d to show the update", id),
		Timeout:  retry.Or(r.settleTimeout, agentCloudSettleTimeout),
		Interval: r.settleInterval,
		Stable:   2,
	}, func(ctx context.Context) (string, error) {
		cloud, err := agentCloudGet(ctx, r.client.TaskAgentClient, id)
		if err != nil {
			return "", fmt.Errorf("reading agent cloud %d after the update: %w", id, err)
		}
		if cloud == nil {
			return "the cloud is not served yet", nil
		}
		return agentCloudDifference(want, agentCloudApplyRead(want, cloud)), nil
	})
	return retry.Describe(err, func(timeout *retry.TimeoutError) string {
		return fmt.Sprintf("agent cloud %d did not show the update %s after it was written (still different: %s)", id, timeout.Timeout, timeout.LastState)
	})
}

// agentCloudDifference names the attributes in which got differs from want,
// empty when they agree.
func agentCloudDifference(want, got agentCloudModel) string {
	var names []string
	for _, f := range []struct {
		name string
		same bool
	}{
		{"name", want.Name.Equal(got.Name)},
		{"acquire_agent_endpoint", want.AcquireAgentEndpoint.Equal(got.AcquireAgentEndpoint)},
		{"release_agent_endpoint", want.ReleaseAgentEndpoint.Equal(got.ReleaseAgentEndpoint)},
		{"get_agent_definition_endpoint", want.GetAgentDefinitionEndpoint.Equal(got.GetAgentDefinitionEndpoint)},
		{"get_agent_request_status_endpoint", want.GetAgentRequestStatusEndpoint.Equal(got.GetAgentRequestStatusEndpoint)},
		{"get_account_parallelism_endpoint", want.GetAccountParallelismEndpoint.Equal(got.GetAccountParallelismEndpoint)},
		{"acquisition_timeout", want.AcquisitionTimeout.Equal(got.AcquisitionTimeout)},
		{"max_parallelism", want.MaxParallelism.Equal(got.MaxParallelism)},
	} {
		if !f.same {
			names = append(names, f.name)
		}
	}
	return strings.Join(names, ", ")
}

// ImportState accepts the integer agent_cloud_id or the cloud's UUID.
func (r *AgentCloudResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	raw := strings.TrimSpace(req.ID)
	var (
		cloud *taskagent.TaskAgentCloud
		err   error
	)
	if uid, parseErr := uuid.Parse(raw); parseErr == nil {
		cloud, err = agentCloudFindByUUID(ctx, r.client.TaskAgentClient, uid)
	} else {
		id, idErr := agentCloudParseID(raw)
		if idErr != nil {
			resp.Diagnostics.AddError("Invalid import ID",
				fmt.Sprintf("expected the integer agent_cloud_id or the UUID of the agent cloud, got %q", req.ID))
			return
		}
		cloud, err = agentCloudGet(ctx, r.client.TaskAgentClient, id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error importing agent cloud", fmt.Sprintf("reading agent cloud %q: %v", req.ID, err))
		return
	}
	if cloud == nil {
		resp.Diagnostics.AddError("Agent cloud not found", fmt.Sprintf("no agent cloud %q", req.ID))
		return
	}
	model := agentCloudApplyRead(agentCloudModel{SharedSecret: types.StringNull()}, cloud)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// agentCloudDeleteTimeout bounds the wait for a deleted agent cloud to stop being served.
const agentCloudDeleteTimeout = 2 * time.Minute

// agentCloudSettleTimeout bounds the wait for an update to show in a read: the
// same bound as the other settle waits of this package, which the service's
// replicas have needed under load.
const agentCloudSettleTimeout = 2 * time.Minute
