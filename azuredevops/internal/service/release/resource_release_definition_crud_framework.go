package release

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// -------------------------------------------------------------------------
// CRUD methods
// -------------------------------------------------------------------------

// Configure captures the provider-configured AggregatedClient.
// It is a no-op until the provider has configured a client.
func (r *releaseDefinitionFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

func (r *releaseDefinitionFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition Create: provider client not yet wired")
		return
	}

	var model releaseDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	def, projectID, err := expandReleaseDefinitionFramework(ctx, &model)
	if err != nil {
		resp.Diagnostics.AddError("Expand error", err.Error())
		return
	}

	created, err := r.client.ReleaseClient.CreateReleaseDefinition(ctx, releaseapi.CreateReleaseDefinitionArgs{
		ReleaseDefinition: def,
		Project:           &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating release definition: %s", err))
		return
	}

	model.ID = types.StringValue(strconv.Itoa(*created.Id))
	plannedTags := model.Tags // the flatten below overwrites it
	resp.Diagnostics.Append(flattenReleaseDefinitionFramework(ctx, created, projectID, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Plan-faithful result: every configured (plan-known) attribute is kept exactly
	// as planned; only server-assigned computed values (unknown in the plan) come
	// from the flattened API response. See mergePlanComputed.
	saveState := func() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
		if resp.Diagnostics.HasError() {
			return
		}
		resp.State.Raw = stripUnknowns(mergePlanComputed(req.Plan.Raw, resp.State.Raw))
	}
	// The definition exists from here on: record it before the follow-up writes, so that one of them
	// failing leaves it in state (Terraform taints it) rather than orphaned on the service.
	saveState()
	if resp.Diagnostics.HasError() {
		return
	}

	// The service ignores isDisabled and the tags on create: they are written by a save and on the tag route.
	saved, err := releaseDefinitionEnsureDisabled(ctx, r.client.ReleaseClient, def, projectID, created)
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("disabling release definition (ID: %d): %s", *created.Id, err))
		return
	}
	if saved != created {
		resp.Diagnostics.Append(flattenReleaseDefinitionFramework(ctx, saved, projectID, &model)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	resp.Diagnostics.Append(r.syncTags(ctx, projectID, *created.Id, &model, plannedTags)...)
	if resp.Diagnostics.HasError() {
		return
	}
	saveState()
}

func (r *releaseDefinitionFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition Read: provider client not yet wired")
		return
	}

	var model releaseDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	defID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("cannot parse definition ID %q: %s", model.ID.ValueString(), err))
		return
	}
	projectID := model.ProjectID.ValueString()

	def, err := r.client.ReleaseClient.GetReleaseDefinition(ctx, releaseapi.GetReleaseDefinitionArgs{
		Project:      &projectID,
		DefinitionId: &defID,
	})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			// Deleted outside Terraform.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release definition (ID: %d): %s", defID, err))
		return
	}

	resp.Diagnostics.Append(flattenReleaseDefinitionFramework(ctx, def, projectID, &model)...)
	// The definition does not carry its tags: read them from their own route, whatever the state holds.
	resp.Diagnostics.Append(r.syncTags(ctx, projectID, defID, &model, types.SetNull(types.StringType))...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *releaseDefinitionFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition Update: provider client not yet wired")
		return
	}

	var model releaseDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state releaseDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The same project written in another way (see ModifyPlan) and nothing else: there is nothing to save.
	if releaseDefinitionWithProject(req.Plan.Raw, state.ProjectID.ValueString()).Equal(req.State.Raw) {
		resp.State.Raw = req.Plan.Raw
		return
	}
	model.ID = state.ID

	def, projectID, err := expandReleaseDefinitionFramework(ctx, &model)
	if err != nil {
		resp.Diagnostics.AddError("Expand error", err.Error())
		return
	}

	defID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("cannot parse definition ID %q: %s", model.ID.ValueString(), err))
		return
	}
	def.Id = &defID
	if !state.Revision.IsNull() && !state.Revision.IsUnknown() {
		rev := int(state.Revision.ValueInt64())
		def.Revision = &rev
	}

	updated, diags := r.saveDefinition(ctx, def, projectID, defID, req.Plan, req.State, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	plannedTags := model.Tags // the flatten below overwrites it
	resp.Diagnostics.Append(flattenReleaseDefinitionFramework(ctx, updated, projectID, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.syncTags(ctx, projectID, defID, &model, plannedTags)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Plan-faithful result: keep every configured (plan-known) attribute as planned;
	// fill only server-assigned computed values from the API response. See
	// mergePlanComputed.
	resp.State.Raw = stripUnknowns(mergePlanComputed(req.Plan.Raw, resp.State.Raw))
}

func (r *releaseDefinitionFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition Delete: provider client not yet wired")
		return
	}

	var model releaseDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	defID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("cannot parse definition ID %q: %s", model.ID.ValueString(), err))
		return
	}
	projectID := model.ProjectID.ValueString()

	if err := r.client.ReleaseClient.DeleteReleaseDefinition(ctx, releaseDefinitionDeleteArgs(&model, projectID, defID)); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting release definition (ID: %d): %s", defID, err))
	}
}

// retryOnStaleRevision calls UpdateReleaseDefinition and, if the API returns a stale-revision
// error (HTTP 400 with "old copy" in the message), re-reads the current revision via
// GetReleaseDefinition and retries the update once. It returns the updated definition or an error.
//
// It takes over a newer revision without looking at what changed, so it is only for the save that follows a create,
// where the definition is moments old. An update goes through saveDefinition, which looks.
func retryOnStaleRevision(
	ctx context.Context,
	rc releaseapi.Client,
	def *releaseapi.ReleaseDefinition,
	projectID string,
	defID int,
) (*releaseapi.ReleaseDefinition, error) {
	updated, err := rc.UpdateReleaseDefinition(ctx, releaseapi.UpdateReleaseDefinitionArgs{
		ReleaseDefinition: def,
		Project:           &projectID,
	})
	if releaseDefinitionIsStaleRevision(err) {
		// Stale-revision conflict: re-read the live revision and retry once.
		freshDef, readErr := rc.GetReleaseDefinition(ctx, releaseapi.GetReleaseDefinitionArgs{
			Project:      &projectID,
			DefinitionId: &defID,
		})
		if readErr != nil {
			return nil, fmt.Errorf("re-reading release definition after revision conflict (ID: %d): %w", defID, readErr)
		}
		def.Revision = freshDef.Revision
		updated, err = rc.UpdateReleaseDefinition(ctx, releaseapi.UpdateReleaseDefinitionArgs{
			ReleaseDefinition: def,
			Project:           &projectID,
		})
	}
	return updated, err
}
