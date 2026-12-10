package work

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TeamMemberCapacityResource)(nil)
	_ resource.ResourceWithConfigure   = (*TeamMemberCapacityResource)(nil)
	_ resource.ResourceWithImportState = (*TeamMemberCapacityResource)(nil)
)

// The capacity API acknowledges a write before every replica serves it: a read
// straight after can still show the previous capacity. Create and Update build
// state from the write's own response and poll the read only when that
// response does not yet show what was asked for.
var (
	teamMemberCapacityPollInterval time.Duration
	teamMemberCapacityPollTimeout  = 90 * time.Second
)

// teamMemberCapacityNotSetMessage is the service's code for a member that has no
// capacity in the iteration (VS403439, CapacityNotSetException, HTTP 400).
const teamMemberCapacityNotSetMessage = "VS403439"

// teamMemberCapacityNotSetTypeKey is the exception type of the same answer.
const teamMemberCapacityNotSetTypeKey = "CapacityNotSetException"

// teamMemberCapacityNotSet reports whether err says there is no capacity (or no
// project, team or iteration to hold one): the capacity is gone.
func teamMemberCapacityNotSet(err error) bool {
	if err == nil {
		return false
	}
	if utils.ResponseWasNotFound(err) {
		return true
	}
	if utils.ResponseWasStatusCode(err, http.StatusBadRequest) {
		return utils.ResponseContainsStatusMessage(err, teamMemberCapacityNotSetMessage) ||
			utils.ResponseWasTypeKey(err, teamMemberCapacityNotSetTypeKey)
	}
	return false
}

// TeamMemberCapacityResource is the terraform-plugin-framework implementation
// of betterado_team_member_capacity.
type TeamMemberCapacityResource struct {
	client *client.AggregatedClient
}

// NewTeamMemberCapacityResource returns a new resource.Resource for betterado_team_member_capacity.
func NewTeamMemberCapacityResource() resource.Resource {
	return &TeamMemberCapacityResource{}
}

func (r *TeamMemberCapacityResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_team_member_capacity"
}

func (r *TeamMemberCapacityResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = teamMemberCapacityResourceSchema()
}

func (r *TeamMemberCapacityResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *TeamMemberCapacityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model teamMemberCapacityModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := teamMemberCapacityKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error creating team member capacity", err.Error())
		return
	}
	if _, d := teamMemberCapacityExpand(ctx, &model); d.HasError() {
		resp.Diagnostics.Append(d...)
		return
	}

	// A member has a capacity (or none) in the iteration before Terraform manages it:
	// record it so that destroying the resource puts it back.
	current, err := r.client.WorkClient.GetCapacityWithIdentityRef(ctx, key.getArgs())
	prior := teamMemberCapacityPriorOf(nil)
	switch {
	case err == nil:
		prior = teamMemberCapacityPriorOf(current)
	case utils.ResponseWasNotFound(err):
		resp.Diagnostics.AddError("Iteration not found", fmt.Sprintf("iteration %s of team %s in project %s does not exist",
			model.IterationID.ValueString(), model.TeamID.ValueString(), model.ProjectID.ValueString()))
		return
	case !teamMemberCapacityNotSet(err):
		resp.Diagnostics.AddError("Error reading team member capacity", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, teamMemberCapacityPriorKey, prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.write(ctx, &model, &resp.State, &resp.Diagnostics, "creating", true)
}

func (r *TeamMemberCapacityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model teamMemberCapacityModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &model, &resp.State, &resp.Diagnostics, "updating", false)
}

// write PATCHes the planned capacity and records the settled result as state. keep is
// true for Create: the state is saved as soon as the write is accepted, before the reads
// that can still fail, so the record of the prior capacity is not lost.
func (r *TeamMemberCapacityResource) write(ctx context.Context, model *teamMemberCapacityModel, state *tfsdk.State, diags *diag.Diagnostics, verb string, keep bool) {
	key, err := teamMemberCapacityKeyOf(model)
	if err != nil {
		diags.AddError("Error "+verb+" team member capacity", err.Error())
		return
	}
	patch, d := teamMemberCapacityExpand(ctx, model)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	written, err := r.client.WorkClient.UpdateCapacityWithIdentityRef(ctx, key.updateArgs(patch))
	if err != nil {
		diags.AddError("Error "+verb+" team member capacity", err.Error())
		return
	}
	if keep {
		kept := *model
		kept.ID = types.StringValue(teamMemberCapacityID(model.ProjectID.ValueString(), model.TeamID.ValueString(), model.IterationID.ValueString(), model.TeamMemberID.ValueString()))
		diags.Append(adoption.Keep(ctx, state, &kept)...)
	}
	settled, settleErr := r.settle(ctx, key, teamMemberCapacityWantedOf(patch), written)
	if settled == nil {
		diags.AddError("Error "+verb+" team member capacity", settleErr.Error())
		return
	}
	diags.Append(teamMemberCapacityFlatten(ctx, settled, model)...)
	if diags.HasError() {
		return
	}
	// The write happened: record the state before reporting a failure to settle,
	// so the resource is tainted by the error and not leaked.
	diags.Append(state.Set(ctx, model)...)
	if settleErr != nil {
		diags.AddError("Error reading team member capacity after "+verb, settleErr.Error())
	}
}

func (r *TeamMemberCapacityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model teamMemberCapacityModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := teamMemberCapacityKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading team member capacity", err.Error())
		return
	}
	got, err := r.client.WorkClient.GetCapacityWithIdentityRef(ctx, key.getArgs())
	if err != nil {
		if teamMemberCapacityNotSet(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading team member capacity", err.Error())
		return
	}
	// A capacity deleted in a live project can be answered with an empty body
	// instead of an error: no member identity means there is no capacity.
	if got == nil || got.TeamMember == nil || got.TeamMember.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(teamMemberCapacityFlatten(ctx, got, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete puts the capacity the member had when the resource adopted it back and reads
// it back; a member that had none is reset to the empty capacity. A resource without a
// record (an imported one) leaves the capacity as it is.
func (r *TeamMemberCapacityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model teamMemberCapacityModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := teamMemberCapacityKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error restoring team member capacity", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Restore(ctx, req.Private, r.restorePlan(key,
		fmt.Sprintf("capacity of member %s in iteration %s of team %s", model.TeamMemberID.ValueString(), model.IterationID.ValueString(), model.TeamID.ValueString())))...)
}

// ImportState accepts "<project_id>/<team_id>/<iteration_id>/<team_member_id>".
// Read fills in every other attribute.
func (r *TeamMemberCapacityResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(strings.TrimSpace(req.ID), "/")
	if len(parts) != 4 {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected \"<project_id>/<team_id>/<iteration_id>/<team_member_id>\", got %q.", req.ID))
		return
	}
	names := []string{"project_id", "team_id", "iteration_id", "team_member_id"}
	for i, part := range parts {
		if _, err := teamMemberCapacityParseUUID(names[i], part); err != nil {
			resp.Diagnostics.AddError("Invalid import ID", err.Error())
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(names[i]), part)...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), teamMemberCapacityID(parts[0], parts[1], parts[2], parts[3]))...)
}

// settle returns the capacity a write produced, ready to become state. The
// write's own response is used when it shows what was asked for; otherwise the
// capacity is read until it does. On timeout it returns the last capacity seen
// (nil when none was) with an error.
func (r *TeamMemberCapacityResource) settle(ctx context.Context, key teamMemberCapacityKey, want teamMemberCapacityWanted, written *azwork.TeamMemberCapacityIdentityRef) (*azwork.TeamMemberCapacityIdentityRef, error) {
	if teamMemberCapacitySatisfied(want, written) {
		return written, nil
	}
	var last *azwork.TeamMemberCapacityIdentityRef
	if written != nil && written.TeamMember != nil && written.TeamMember.Id != nil {
		last = written
	}
	got, err := retry.UntilValue(ctx, retry.Options{
		What:      "the capacity to show the written values",
		Timeout:   teamMemberCapacityPollTimeout,
		Interval:  teamMemberCapacityPollInterval,
		Retryable: teamMemberCapacityNotSet,
	}, func(ctx context.Context) (*azwork.TeamMemberCapacityIdentityRef, bool, error) {
		got, err := r.client.WorkClient.GetCapacityWithIdentityRef(ctx, key.getArgs())
		if err != nil {
			return last, false, err
		}
		if got != nil && got.TeamMember != nil && got.TeamMember.Id != nil {
			last = got
		}
		return got, teamMemberCapacitySatisfied(want, got), nil
	})
	if err != nil {
		return last, retry.Describe(err, func(timeout *retry.TimeoutError) string {
			return fmt.Sprintf("the capacity did not show the written values within %s", timeout.Timeout)
		})
	}
	return got, nil
}

// teamMemberCapacityEmptyPatch clears the activities and days off (see
// teamMemberCapacityNoActivities for how the service spells no activities).
func teamMemberCapacityEmptyPatch() *azwork.CapacityPatch {
	activities := teamMemberCapacityNoActivities()
	daysOff := []azwork.DateRange{}
	return &azwork.CapacityPatch{Activities: &activities, DaysOff: &daysOff}
}
