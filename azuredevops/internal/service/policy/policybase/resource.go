package policybase

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ resource.Resource                = (*policyResource)(nil)
	_ resource.ResourceWithConfigure   = (*policyResource)(nil)
	_ resource.ResourceWithImportState = (*policyResource)(nil)
)

// policyResource is the resource behind every policy type.
type policyResource struct {
	spec      Spec
	client    *client.AggregatedClient
	attrTypes map[string]attr.Type
}

// NewResource returns the resource of a policy type.
func NewResource(spec Spec) resource.Resource {
	return &policyResource{spec: spec, attrTypes: spec.resourceAttrTypes()}
}

func (r *policyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + r.spec.TypeSuffix
}

func (r *policyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *policyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.spec.resourceSchema()
}

func (r *policyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan, diags := load(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	pc, projectID, diags := r.spec.Expand(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.PolicyClient.CreatePolicyConfiguration(r.client.Ctx, policy.CreatePolicyConfigurationArgs{
		Configuration: pc, Project: &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating "+r.spec.Subject, err.Error())
		return
	}
	if r.spec.CreateNamesMissingID && (created == nil || created.Id == nil) {
		resp.Diagnostics.AddError("Error creating "+r.spec.Subject, "the service returned no policy configuration id")
		return
	}
	// State is built from the write's own response: the service can still serve
	// the previous object to a read issued straight after the write.
	resp.Diagnostics.Append(r.persist(ctx, &resp.State, plan, created, projectID)...)
}

func (r *policyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state, diags := load(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	policyID, err := strconv.Atoi(state.String(attrID).ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid policy ID", err.Error())
		return
	}
	projectID := state.String(attrProjectID).ValueString()
	pc, err := r.client.PolicyClient.GetPolicyConfiguration(r.client.Ctx, policy.GetPolicyConfigurationArgs{
		Project: &projectID, ConfigurationId: &policyID,
	})
	if utils.ResponseWasNotFound(err) || (err == nil && pc != nil && pc.IsDeleted != nil && *pc.IsDeleted) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.spec.Subject, err.Error())
		return
	}
	resp.Diagnostics.Append(r.persist(ctx, &resp.State, state, pc, projectID)...)
}

func (r *policyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan, diags := load(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	state, diags := load(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan = plan.With(attrID, state.String(attrID))
	pc, projectID, diags := r.spec.Expand(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if pc.Id == nil {
		resp.Diagnostics.AddError("Invalid policy ID",
			fmt.Sprintf("the policy configuration ID %q is not an integer", plan.String(attrID).ValueString()))
		return
	}
	updated, err := r.client.PolicyClient.UpdatePolicyConfiguration(r.client.Ctx, policy.UpdatePolicyConfigurationArgs{
		ConfigurationId: pc.Id, Configuration: pc, Project: &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating "+r.spec.Subject, err.Error())
		return
	}
	resp.Diagnostics.Append(r.persist(ctx, &resp.State, plan, updated, projectID)...)
}

func (r *policyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	state, diags := load(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	policyID, err := strconv.Atoi(state.String(attrID).ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid policy ID", err.Error())
		return
	}
	projectID := state.String(attrProjectID).ValueString()
	err = r.client.PolicyClient.DeletePolicyConfiguration(r.client.Ctx, policy.DeletePolicyConfigurationArgs{
		ConfigurationId: &policyID, Project: &projectID,
	})
	if err != nil && !(r.spec.DeleteToleratesGone && utils.ResponseWasNotFound(err)) {
		resp.Diagnostics.AddError("Error deleting "+r.spec.Subject, err.Error())
	}
}

// ImportState takes <project_id>/<policy_id>; the read that follows fills in
// the rest.
func (r *policyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	if len(parts) != 2 {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected format: <project_id>/<policy_id>, got: %s", req.ID))
		return
	}
	projectID := parts[0]
	policyIDStr := parts[1]
	if _, err := strconv.Atoi(policyIDStr); err != nil {
		resp.Diagnostics.AddError("Invalid policy ID in import",
			fmt.Sprintf("policy ID must be an integer, got: %s", policyIDStr))
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attrProjectID), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attrID), policyIDStr)...)
}

// persist flattens a configuration the service returned into prior and stores
// the result as the state.
func (r *policyResource) persist(ctx context.Context, state objectSetter, prior Values, pc *policy.PolicyConfiguration, projectID string) diag.Diagnostics {
	values, diags := r.spec.Flatten(ctx, prior, pc, projectID)
	if diags.HasError() {
		return diags
	}
	diags.Append(store(ctx, state, r.attrTypes, values)...)
	return diags
}
