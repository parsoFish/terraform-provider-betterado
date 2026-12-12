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
	_ resource.Resource                   = (*TeamIterationCapacityResource)(nil)
	_ resource.ResourceWithConfigure      = (*TeamIterationCapacityResource)(nil)
	_ resource.ResourceWithImportState    = (*TeamIterationCapacityResource)(nil)
	_ resource.ResourceWithValidateConfig = (*TeamIterationCapacityResource)(nil)
)

// The capacity API acknowledges a write before every replica serves it: a read
// straight after can still show the previous capacities. The replace answers
// with the members only, without the totals the state needs, so Create and
// Update read the capacities until they show what was written.
var (
	teamIterationCapacityPollInterval time.Duration
	teamIterationCapacityPollTimeout  = 90 * time.Second
)

// teamIterationCapacityGone reports whether err says the project, team or
// iteration that holds the capacities no longer exists.
func teamIterationCapacityGone(err error) bool {
	return err != nil && utils.ResponseWasNotFound(err)
}

// TeamIterationCapacityResource is the terraform-plugin-framework implementation
// of betterado_team_iteration_capacity.
type TeamIterationCapacityResource struct {
	client *client.AggregatedClient
}

// NewTeamIterationCapacityResource returns a new resource.Resource for betterado_team_iteration_capacity.
func NewTeamIterationCapacityResource() resource.Resource {
	return &TeamIterationCapacityResource{}
}

func (r *TeamIterationCapacityResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_team_iteration_capacity"
}

func (r *TeamIterationCapacityResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = teamIterationCapacityResourceSchema()
}

func (r *TeamIterationCapacityResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig rejects a member listed twice: the service holds one capacity
// per member and the replace would keep only one of them.
func (r *TeamIterationCapacityResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var model teamIterationCapacityModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() || model.TeamMembers.IsNull() || model.TeamMembers.IsUnknown() {
		return
	}
	var members []teamIterationCapacityMemberModel
	resp.Diagnostics.Append(model.TeamMembers.ElementsAs(ctx, &members, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	seen := map[string]bool{}
	for _, member := range members {
		if member.TeamMemberID.IsNull() || member.TeamMemberID.IsUnknown() {
			continue
		}
		id := teamIterationCapacityMemberID(member.TeamMemberID.ValueString())
		if seen[id] {
			resp.Diagnostics.AddAttributeError(path.Root("team_members"), "Duplicate team member",
				fmt.Sprintf("The member %s is listed more than once in team_members; list each member once.", member.TeamMemberID.ValueString()))
			return
		}
		seen[id] = true
	}
}

func (r *TeamIterationCapacityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model teamIterationCapacityModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := teamIterationCapacityKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error creating team iteration capacity", err.Error())
		return
	}

	// An iteration has a capacity before Terraform manages it: record it so that
	// destroying the resource puts it back.
	current, err := r.client.WorkClient.GetCapacitiesWithIdentityRefAndTotals(ctx, key.getArgs())
	if err != nil {
		if teamIterationCapacityGone(err) {
			resp.Diagnostics.AddError("Iteration not found", fmt.Sprintf("iteration %s of team %s in project %s does not exist",
				model.IterationID.ValueString(), model.TeamID.ValueString(), model.ProjectID.ValueString()))
			return
		}
		resp.Diagnostics.AddError("Error reading team iteration capacity", err.Error())
		return
	}
	if current == nil || current.TeamMembers == nil {
		resp.Diagnostics.AddError("Error reading team iteration capacity", "the service returned no capacities for the iteration")
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, teamIterationCapacityPriorKey, teamIterationCapacityPriorOf(current))...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.write(ctx, &model, &resp.State, &resp.Diagnostics, "creating", true)
}

func (r *TeamIterationCapacityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model teamIterationCapacityModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &model, &resp.State, &resp.Diagnostics, "updating", false)
}

// write replaces the capacities with the planned ones and records the settled
// result as state.
//
// keep is true for Create: the state is saved as soon as the replace is accepted,
// before the reads that can still fail, so the record of the prior capacity is not lost.
func (r *TeamIterationCapacityResource) write(ctx context.Context, model *teamIterationCapacityModel, state *tfsdk.State, diags *diag.Diagnostics, verb string, keep bool) {
	key, err := teamIterationCapacityKeyOf(model)
	if err != nil {
		diags.AddError("Error "+verb+" team iteration capacity", err.Error())
		return
	}
	want, d := teamIterationCapacityExpand(ctx, model)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	if _, err := r.client.WorkClient.ReplaceCapacitiesWithIdentityRef(ctx, key.replaceArgs(want)); err != nil {
		diags.AddError("Error "+verb+" team iteration capacity", err.Error())
		return
	}
	if keep {
		kept := *model
		kept.ID = types.StringValue(teamIterationCapacityID(model.ProjectID.ValueString(), model.TeamID.ValueString(), model.IterationID.ValueString()))
		diags.Append(adoption.Keep(ctx, state, &kept)...)
	}
	settled, settleErr := r.settle(ctx, key, want)
	if settled == nil {
		diags.AddError("Error "+verb+" team iteration capacity", settleErr.Error())
		return
	}
	diags.Append(teamIterationCapacityFlatten(ctx, settled, model, false)...)
	if diags.HasError() {
		return
	}
	// The write happened: record the state before reporting a failure to settle,
	// so the resource is tainted by the error and not leaked.
	diags.Append(state.Set(ctx, model)...)
	if settleErr != nil {
		diags.AddError("Error reading team iteration capacity after "+verb, settleErr.Error())
	}
}

func (r *TeamIterationCapacityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model teamIterationCapacityModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := teamIterationCapacityKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading team iteration capacity", err.Error())
		return
	}
	got, err := r.client.WorkClient.GetCapacitiesWithIdentityRefAndTotals(ctx, key.getArgs())
	if err != nil {
		if teamIterationCapacityGone(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading team iteration capacity", err.Error())
		return
	}
	// A deleted team or iteration in a live project can be answered with an
	// empty body instead of an error.
	if got == nil || got.TeamMembers == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(teamIterationCapacityFlatten(ctx, got, &model, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete puts the capacity the iteration's members had when the resource adopted it
// back and reads it back. Members the record does not hold are reset to no capacity.
// A resource without a record (an imported one) leaves the capacities as they are.
func (r *TeamIterationCapacityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model teamIterationCapacityModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := teamIterationCapacityKeyOf(&model)
	if err != nil {
		resp.Diagnostics.AddError("Error restoring team iteration capacity", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Restore(ctx, req.Private, r.restorePlan(key,
		fmt.Sprintf("capacity of iteration %s of team %s", model.IterationID.ValueString(), model.TeamID.ValueString())))...)
}

// ImportState accepts "<project_id>/<team_id>/<iteration_id>". Read fills in the
// members that hold capacity.
func (r *TeamIterationCapacityResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(strings.TrimSpace(req.ID), "/")
	if len(parts) != 3 {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected \"<project_id>/<team_id>/<iteration_id>\", got %q.", req.ID))
		return
	}
	names := []string{"project_id", "team_id", "iteration_id"}
	for i, part := range parts {
		if _, err := teamIterationCapacityParseUUID(names[i], part); err != nil {
			resp.Diagnostics.AddError("Invalid import ID", err.Error())
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(names[i]), part)...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), teamIterationCapacityID(parts[0], parts[1], parts[2]))...)
}

// settle reads the capacities until they show what a replace wrote and returns
// them, ready to become state. On timeout it returns the last capacities seen
// (nil when none were) with an error.
func (r *TeamIterationCapacityResource) settle(ctx context.Context, key teamIterationCapacityKey, want []azwork.TeamMemberCapacityIdentityRef) (*azwork.TeamCapacity, error) {
	var last *azwork.TeamCapacity
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     "the capacities to show the written values",
		Timeout:  teamIterationCapacityPollTimeout,
		Interval: teamIterationCapacityPollInterval,
		// The route can answer a freshly written iteration with an error for a moment.
		Retryable: func(err error) bool {
			return teamIterationCapacityGone(err) || utils.ResponseWasStatusCode(err, http.StatusBadRequest)
		},
	}, func(ctx context.Context) (*azwork.TeamCapacity, bool, error) {
		got, err := r.client.WorkClient.GetCapacitiesWithIdentityRefAndTotals(ctx, key.getArgs())
		if err != nil {
			return last, false, err
		}
		if got != nil && got.TeamMembers != nil {
			last = got
		}
		return got, teamIterationCapacitySatisfied(want, got), nil
	})
	if err != nil {
		return last, retry.Describe(err, func(timeout *retry.TimeoutError) string {
			return fmt.Sprintf("the capacities did not show the written values within %s", timeout.Timeout)
		})
	}
	return got, nil
}
