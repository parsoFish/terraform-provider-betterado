package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

var (
	_ resource.Resource                     = (*endpointResource)(nil)
	_ resource.ResourceWithConfigure        = (*endpointResource)(nil)
	_ resource.ResourceWithImportState      = (*endpointResource)(nil)
	_ resource.ResourceWithConfigValidators = (*endpointResource)(nil)
	_ resource.ResourceWithValidateConfig   = (*endpointResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*endpointResource)(nil)
	_ resource.ResourceWithMoveState        = (*endpointResource)(nil)
)

// endpointResource is the resource behind every typed service endpoint.
type endpointResource struct {
	spec      endpointSpec
	client    *client.AggregatedClient
	schema    rschema.Schema
	attrTypes map[string]attr.Type
}

// newEndpointResource returns the resource of a kind.
func newEndpointResource(spec endpointSpec) *endpointResource {
	schema := spec.resourceSchema()
	return &endpointResource{spec: spec, schema: schema, attrTypes: schema.Type().(types.ObjectType).AttrTypes}
}

func (r *endpointResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_" + r.spec.TypeName
}

func (r *endpointResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema
}

func (r *endpointResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		summary := r.spec.Style.ProviderDataSummary
		if summary == "" {
			summary = "Unexpected Provider Data"
		}
		resp.Diagnostics.AddError(summary, fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *endpointResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	if r.spec.ConfigValidators == nil {
		return nil
	}
	return r.spec.ConfigValidators()
}

func (r *endpointResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if r.spec.ValidateConfig != nil {
		r.spec.ValidateConfig(ctx, req, resp)
	}
}

func (r *endpointResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.spec.ModifyPlan != nil {
		r.spec.ModifyPlan(ctx, req, resp)
	}
}

func (r *endpointResource) MoveState(ctx context.Context) []resource.StateMover {
	if r.spec.MoveState == nil {
		return nil
	}
	return r.spec.MoveState(ctx)
}

func notConfigured(d *diag.Diagnostics) {
	d.AddError("Provider not configured", "The provider has not been configured.")
}

// ── write ────────────────────────────────────────────────────────────────────

// build turns what a kind sends into the request body. id is nil on create.
func (s endpointSpec) build(plan endpointValues, wire endpointWire, projectID uuid.UUID, id *uuid.UUID) *serviceendpoint.ServiceEndpoint {
	name := plan.str(attrEndpointName).ValueString()
	description := plan.str(attrEndpointDesc).ValueString()
	endpointType := s.EndpointType
	if wire.Type != "" {
		endpointType = wire.Type
	}
	ep := &serviceendpoint.ServiceEndpoint{
		Id:          id,
		Name:        converter.String(name),
		Owner:       converter.String(endpointOwner),
		Description: converter.String(description),
		Type:        converter.String(endpointType),
		Url:         wire.URL,
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
				Name:             converter.String(name),
				Description:      converter.String(description),
			},
		},
	}
	if !wire.NoAuthorization {
		ep.Authorization = &serviceendpoint.EndpointAuthorization{Scheme: converter.String(wire.Scheme)}
		if wire.Params != nil {
			params := wire.Params
			ep.Authorization.Parameters = &params
		}
	}
	if wire.Data != nil {
		data := wire.Data
		ep.Data = &data
	}
	if wire.Customize != nil {
		wire.Customize(ep, projectID)
	}
	return ep
}

// authorizationMap is the value of the computed authorization attribute.
func authorizationMap(ctx context.Context, scheme string) types.Map {
	m, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{"scheme": scheme})
	return m
}

// writeState builds the state after a write: the kind's own WriteState, else
// the response read the way a read reads it (Style.WriteFromResponse), else
// the plan with the scheme that was sent.
func (r *endpointResource) writeState(ctx context.Context, verb string, plan, prior endpointValues, written *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, diag.Diagnostics) {
	var diags diag.Diagnostics
	switch {
	case r.spec.WriteStateDiags != nil:
		return r.spec.WriteStateDiags(ctx, plan, prior, written, wire)
	case r.spec.WriteState != nil:
		state, err := r.spec.WriteState(ctx, plan, prior, written, wire)
		if err != nil {
			summary := r.spec.Style.WriteStateSummary
			if summary == "" {
				summary = "Error reading the " + verb + " " + r.spec.subject()
			}
			diags.AddError(summary, err.Error())
		}
		return state, diags
	case r.spec.Style.WriteFromResponse:
		return r.refresh(ctx, plan, written)
	}
	return plan.with(attrEndpointAuth, authorizationMap(ctx, wire.Scheme)), diags
}

func (s endpointSpec) expand(ctx context.Context, plan, prior endpointValues) (endpointWire, diag.Diagnostics) {
	if s.ExpandWithPrior != nil {
		return s.ExpandWithPrior(ctx, plan, prior)
	}
	return s.Expand(ctx, plan)
}

func (r *endpointResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	plan, diags := loadEndpointValues(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, ok := r.spec.parseProject(&resp.Diagnostics, opCreate, plan.str(attrEndpointProj).ValueString())
	if !ok {
		return
	}
	wire, diags := r.spec.expand(ctx, plan, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	sent := r.spec.build(plan, wire, projectID, nil)
	created, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{Endpoint: sent})
	if err != nil {
		resp.Diagnostics.AddError("Error creating "+r.spec.subject(), r.spec.apiDetail("creating", nil, err))
		return
	}
	if created == nil || created.Id == nil {
		detail := r.spec.Style.NoIDDetail
		if detail == "" {
			detail = "the service returned no ID for the new service endpoint"
		}
		resp.Diagnostics.AddError("Error creating "+r.spec.subject(), detail)
		return
	}
	state, diags := r.writeState(ctx, "created", plan, nil, created, wire)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state = state.with(attrEndpointID, types.StringValue(created.Id.String()))
	resp.Diagnostics.Append(storeEndpointValues(ctx, &resp.State, r.attrTypes, state)...)
	r.afterWrite(ctx, opCreate, state, sent, created, &resp.Diagnostics)
}

func (r *endpointResource) afterWrite(ctx context.Context, op idOp, state endpointValues, sent, written *serviceendpoint.ServiceEndpoint, d *diag.Diagnostics) {
	if r.spec.AfterWrite == nil || d.HasError() {
		return
	}
	d.Append(r.spec.AfterWrite(ctx, r.client, op, state, sent, written)...)
}

func (r *endpointResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	state, diags := loadEndpointValues(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpointID, ok := r.spec.parseID(&resp.Diagnostics, opRead, state.str(attrEndpointID).ValueString())
	if !ok {
		return
	}
	projectID := state.str(attrEndpointProj).ValueString()
	if r.spec.Style.CanonicalProject {
		project, ok := r.spec.parseProject(&resp.Diagnostics, opRead, projectID)
		if !ok {
			return
		}
		projectID = project.String()
	}
	ep, err := r.client.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpointID,
		Project:    &projectID,
	})
	if err != nil {
		if r.spec.isGone(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading "+r.spec.subject(), r.spec.apiDetail(opRead, &endpointID, err))
		return
	}
	if ep == nil || ep.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	refreshed, diags := r.refresh(ctx, state, ep)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(storeEndpointValues(ctx, &resp.State, r.attrTypes, refreshed)...)
}

// refresh updates state from the endpoint a read returned: the shared
// attributes and the authorization scheme, then the kind's own.
func (r *endpointResource) refresh(ctx context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
	state = state.withEndpointString(attrEndpointName, ep.Name).withEndpointString(attrEndpointDesc, ep.Description)
	if _, hasURL := r.attrTypes[r.spec.urlAttr()]; hasURL {
		state = state.withEndpointString(r.spec.urlAttr(), ep.Url)
	}
	state = state.with(attrEndpointAuth, serviceEndpointAuthMap(ctx, ep))
	if r.spec.Refresh == nil {
		return state, nil
	}
	return r.spec.Refresh(ctx, state, ep)
}

// withEndpointString sets a string attribute from a response field, keeping the current value when the response omits it.
func (v endpointValues) withEndpointString(name string, value *string) endpointValues {
	if value == nil {
		return v
	}
	return v.with(name, types.StringValue(*value))
}

func (r *endpointResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	plan, diags := loadEndpointValues(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	prior, diags := loadEndpointValues(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.spec.BeforeUpdate != nil {
		resp.Diagnostics.Append(r.spec.BeforeUpdate(plan, prior)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	endpointID, ok := r.spec.parseID(&resp.Diagnostics, opUpdate, prior.str(attrEndpointID).ValueString())
	if !ok {
		return
	}
	projectID, ok := r.spec.parseProject(&resp.Diagnostics, opUpdate, plan.str(attrEndpointProj).ValueString())
	if !ok {
		return
	}
	wire, diags := r.spec.expand(ctx, plan, prior)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	sent := r.spec.build(plan, wire, projectID, &endpointID)
	updated, err := r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   sent,
		EndpointId: &endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating "+r.spec.subject(), r.spec.apiDetail(opUpdate, &endpointID, err))
		return
	}
	if updated == nil && r.spec.Style.UpdateNoResultDetail != "" {
		resp.Diagnostics.AddError("Error updating "+r.spec.subject(), r.spec.Style.UpdateNoResultDetail)
		return
	}
	written := serviceendpoint.ServiceEndpoint{}
	if updated != nil {
		written = *updated
	}
	written.Id = &endpointID
	state, diags := r.writeState(ctx, "updated", plan, prior, &written, wire)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state = state.with(attrEndpointID, prior.str(attrEndpointID))
	resp.Diagnostics.Append(storeEndpointValues(ctx, &resp.State, r.attrTypes, state)...)
	r.afterWrite(ctx, opUpdate, state, sent, &written, &resp.Diagnostics)
}

func (r *endpointResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		notConfigured(&resp.Diagnostics)
		return
	}
	state, diags := loadEndpointValues(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpointID, ok := r.spec.parseID(&resp.Diagnostics, opDelete, state.str(attrEndpointID).ValueString())
	if !ok {
		return
	}
	projectIDs := []string{state.str(attrEndpointProj).ValueString()}
	if r.spec.Style.CanonicalProject {
		project, ok := r.spec.parseProject(&resp.Diagnostics, opDelete, projectIDs[0])
		if !ok {
			return
		}
		projectIDs[0] = project.String()
	}
	err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	})
	if err != nil && !(r.spec.Style.DeleteToleratesGone && r.spec.isGone(err)) {
		resp.Diagnostics.AddError("Error deleting "+r.spec.subject(), r.spec.apiDetail(opDelete, &endpointID, err))
	}
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>"
// (the project may be given by name). The Read that follows fills in the rest.
func (r *endpointResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
	if resp.Diagnostics.HasError() {
		return
	}
	for name, value := range r.spec.ImportValues {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
	for _, name := range r.spec.ImportEmptyLists {
		list, ok := r.attrTypes[name].(types.ListType)
		if !ok {
			resp.Diagnostics.AddError("Internal error", fmt.Sprintf("%s is not a list attribute", name))
			continue
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), types.ListValueMust(list.ElemType, []attr.Value{}))...)
	}
}
