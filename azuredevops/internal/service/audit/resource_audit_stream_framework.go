package audit

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/auditstreams"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*AuditStreamResource)(nil)
	_ resource.ResourceWithConfigure      = (*AuditStreamResource)(nil)
	_ resource.ResourceWithImportState    = (*AuditStreamResource)(nil)
	_ resource.ResourceWithValidateConfig = (*AuditStreamResource)(nil)
)

// Bounds on waiting for a stream to show a status that was written. Variables
// so a test can shorten them.
var (
	auditStreamPollInterval = 2 * time.Second
	auditStreamPollTimeout  = 2 * time.Minute
)

// AuditStreamResource is the terraform-plugin-framework implementation of
// betterado_audit_stream.
type AuditStreamResource struct {
	client *client.AggregatedClient
}

// NewAuditStreamResource returns a new resource.Resource.
func NewAuditStreamResource() resource.Resource {
	return &AuditStreamResource{}
}

func (r *AuditStreamResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_audit_stream"
}

func (r *AuditStreamResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = auditStreamSchema()
}

func (r *AuditStreamResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

// ValidateConfig checks the inputs against the sink they are for.
func (r *AuditStreamResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config auditStreamModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.ConsumerType.IsNull() || config.ConsumerType.IsUnknown() || config.ConsumerInputs.IsNull() || config.ConsumerInputs.IsUnknown() {
		return
	}
	// A value that is not known yet is present but cannot be judged empty.
	inputs := map[string]string{}
	for key, value := range config.ConsumerInputs.Elements() {
		text, ok := value.(types.String)
		switch {
		case !ok:
			resp.Diagnostics.AddAttributeError(path.Root("consumer_inputs"), "Invalid consumer_inputs", fmt.Sprintf("input %q is not a string", key))
		case text.IsUnknown():
			inputs[key] = "(known after apply)"
		case !text.IsNull():
			inputs[key] = text.ValueString()
		}
	}
	for _, problem := range auditStreamCheckInputs(config.ConsumerType.ValueString(), inputs) {
		resp.Diagnostics.AddAttributeError(path.Root("consumer_inputs"), "Invalid consumer_inputs", problem)
	}
}

// auditStreamAwait polls the stream until accept holds for it; wanted says
// what is waited for. A 404 right after a write is the service not having
// caught up, so it is retried; any other error ends the wait.
func auditStreamAwait(ctx context.Context, c auditstreams.Client, id int, wanted string, accept func(*auditstreams.Stream) bool) (*auditstreams.Stream, error) {
	ctx, cancel := context.WithTimeout(ctx, auditStreamPollTimeout)
	defer cancel()
	last := "no stream seen"
	for {
		stream, err := c.GetStream(ctx, id)
		switch {
		case err == nil && stream != nil && accept(stream):
			return stream, nil
		case err == nil && stream != nil:
			last = fmt.Sprintf("status %q, display name %q", stream.Status, stream.DisplayName)
			if stream.StatusReason != "" {
				last += fmt.Sprintf(" (%s)", stream.StatusReason)
			}
		case err != nil && !utils.ResponseWasNotFound(err):
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("timed out after %s waiting for audit stream %d to show %s; last seen: %s", auditStreamPollTimeout, id, wanted, last)
		case <-time.After(auditStreamPollInterval):
		}
	}
}

// auditStreamPlannedStatus is the status a plan fixes, empty when it leaves it to the service.
func auditStreamPlannedStatus(plan auditStreamModel) string {
	if plan.Status.IsNull() || plan.Status.IsUnknown() {
		return ""
	}
	return plan.Status.ValueString()
}

// auditStreamApplyStatus brings a stream to the wanted status: the status call
// when the stream shows another, then, when the answer does not show the wanted
// status (or is empty), a wait for a read that does. A want of "" leaves the
// stream as it is.
func auditStreamApplyStatus(ctx context.Context, c auditstreams.Client, current *auditstreams.Stream, want string) (*auditstreams.Stream, error) {
	if want == "" || auditStreamStatusOf(current.Status) == want {
		return current, nil
	}
	written, err := c.UpdateStreamStatus(ctx, current.ID, want)
	if err != nil {
		return current, fmt.Errorf("setting the status to %q: %w", want, err)
	}
	if written != nil && auditStreamStatusOf(written.Status) == want {
		return written, nil
	}
	return auditStreamAwait(ctx, c, current.ID, fmt.Sprintf("status %q", want), func(stream *auditstreams.Stream) bool {
		return auditStreamStatusOf(stream.Status) == want
	})
}

func (r *AuditStreamResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan auditStreamModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	write, diags := auditStreamExpand(ctx, plan, 0, "")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	days := 0
	if !plan.DaysToBackfill.IsNull() && !plan.DaysToBackfill.IsUnknown() {
		days = int(plan.DaysToBackfill.ValueInt64())
	}

	c := r.client.AuditStreamsClient
	created, err := c.CreateStream(ctx, write, days)
	if err != nil {
		resp.Diagnostics.AddError("Error creating audit stream", err.Error())
		return
	}
	if created == nil || created.ID <= 0 {
		resp.Diagnostics.AddError("Error creating audit stream", "the service returned no stream id")
		return
	}

	// The stream exists from here on: keep it in state even when a later step
	// fails, so the failure taints it instead of orphaning it.
	state, diags := auditStreamSettle(plan, created)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)

	final, err := auditStreamApplyStatus(ctx, c, created, auditStreamPlannedStatus(plan))
	if err != nil {
		resp.Diagnostics.AddError("Error setting the status of the new audit stream", err.Error())
		return
	}
	state, diags = auditStreamSettle(plan, final)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AuditStreamResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var prior auditStreamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := auditStreamParseID(prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid audit stream ID", err.Error())
		return
	}
	stream, err := r.client.AuditStreamsClient.GetStream(ctx, id)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading audit stream", err.Error())
		return
	}
	if stream == nil || stream.ID <= 0 || stream.Status == auditstreams.StatusDeleted {
		resp.State.RemoveResource(ctx)
		return
	}
	state, diags := auditStreamSettle(prior, stream)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AuditStreamResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, prior auditStreamModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := auditStreamParseID(prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid audit stream ID", err.Error())
		return
	}
	write, diags := auditStreamExpand(ctx, plan, id, prior.DisplayName.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	c := r.client.AuditStreamsClient
	var current *auditstreams.Stream
	if !plan.ConsumerInputs.Equal(prior.ConsumerInputs) || write.DisplayName != prior.DisplayName.ValueString() {
		current, err = c.UpdateStream(ctx, write)
		if err != nil {
			resp.Diagnostics.AddError("Error updating audit stream", err.Error())
			return
		}
		// The service may answer a write without the stream, and a read taken
		// right after it can show the old values: wait (bounded) for the new
		// display name.
		if current == nil || current.ID <= 0 {
			current, err = auditStreamAwait(ctx, c, id, fmt.Sprintf("display name %q", write.DisplayName), func(stream *auditstreams.Stream) bool {
				return write.DisplayName == "" || stream.DisplayName == write.DisplayName
			})
			if err != nil {
				resp.Diagnostics.AddError("Error reading audit stream after the update", err.Error())
				return
			}
		}
	} else {
		current, err = c.GetStream(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Error reading audit stream", err.Error())
			return
		}
		if current == nil || current.ID <= 0 {
			resp.Diagnostics.AddError("Error reading audit stream", "the service returned no stream")
			return
		}
	}
	// Status is applied from what the stream shows now, not from the prior state.
	final, err := auditStreamApplyStatus(ctx, c, current, auditStreamPlannedStatus(plan))
	if err != nil {
		// The write above happened: keep what the stream shows.
		if state, d := auditStreamSettle(plan, current); !d.HasError() {
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		}
		resp.Diagnostics.AddError("Error setting the status of the audit stream", err.Error())
		return
	}
	state, diags := auditStreamSettle(plan, final)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AuditStreamResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state auditStreamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := auditStreamParseID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid audit stream ID", err.Error())
		return
	}
	if err := r.client.AuditStreamsClient.DeleteStream(ctx, id); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting audit stream", err.Error())
	}
}

// ImportState adopts an existing stream by its integer stream id. The inputs
// are the service's (secrets masked) and days_to_backfill stays unset.
func (r *AuditStreamResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := auditStreamParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("unexpected import ID %q, expected the integer stream id: %s", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), fmt.Sprint(id))...)
}
