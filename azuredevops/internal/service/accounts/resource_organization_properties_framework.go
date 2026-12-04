package accounts

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

var (
	_ resource.Resource                = (*organizationPropertiesResource)(nil)
	_ resource.ResourceWithConfigure   = (*organizationPropertiesResource)(nil)
	_ resource.ResourceWithImportState = (*organizationPropertiesResource)(nil)
)

// organizationPropertiesResource implements betterado_organization_properties: a
// set of custom properties on the organization the provider is configured for.
// The Properties route of the Organization area is PATCH-only, so the bag is
// written there and read back from the Organizations/Me record.
type organizationPropertiesResource struct {
	client *client.AggregatedClient
	waiter organizationPropertiesWaiter
}

// NewOrganizationPropertiesResource returns the betterado_organization_properties resource.
func NewOrganizationPropertiesResource() resource.Resource {
	return &organizationPropertiesResource{
		waiter: organizationPropertiesWaiter{
			timeout:  organizationPropertiesWaitTimeout,
			interval: organizationPropertiesWaitInterval,
		},
	}
}

type organizationPropertiesModel struct {
	ID         types.String `tfsdk:"id"`
	Properties types.Map    `tfsdk:"properties"`
}

func (r *organizationPropertiesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_properties"
}

func (r *organizationPropertiesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages custom properties on the Azure DevOps organization the provider is configured for. " +
			"Only the properties listed here are managed: other properties of the organization are left alone, and destroying the resource removes exactly the listed ones. " +
			"The service offers no way to read a single property bag, so the properties are read back from the organization record.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The id of the organization.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"properties": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The properties to set, by name. Setting a name that already exists on the organization replaces its value.",
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1)),
					mapvalidator.NoNullValues(),
				},
			},
		},
	}
}

func (r *organizationPropertiesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

// organization returns the organization client and the organization name.
func (r *organizationPropertiesResource) organization() (organization.Client, string, error) {
	if r.client == nil || r.client.OrganizationClient == nil {
		return nil, "", errors.New("the organization client is not configured")
	}
	name, err := organizationPropertiesName(r.client.OrganizationURL)
	if err != nil {
		return nil, "", err
	}
	return r.client.OrganizationClient, name, nil
}

func (r *organizationPropertiesResource) readMe(ctx context.Context) (*organization.ParentOrganization, error) {
	oc, name, err := r.organization()
	if err != nil {
		return nil, err
	}
	org, err := oc.GetParentOrganization(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("reading the organization record: %w", err)
	}
	if org == nil || org.Id == nil || *org.Id == "" {
		return nil, errors.New("the organization record carries no id")
	}
	return org, nil
}

// organizationPropertiesMatches reports whether every key of want has the wanted
// value on the record, and none of the keys in gone is on it.
func organizationPropertiesMatches(org *organization.ParentOrganization, want map[string]string, gone []string) bool {
	have, err := organizationPropertiesSelect(org, organizationPropertiesSortedKeys(want))
	if err != nil {
		return false
	}
	for k, v := range want {
		if got, ok := have[k]; !ok || got != v {
			return false
		}
	}
	for _, k := range gone {
		if _, present := org.Properties[k]; present {
			return false
		}
	}
	return true
}

func (r *organizationPropertiesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan organizationPropertiesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planned, diags := organizationPropertiesFromMap(ctx, plan.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, err := r.apply(ctx, nil, planned)
	if err != nil {
		resp.Diagnostics.AddError("Error setting organization properties", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *organizationPropertiesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior organizationPropertiesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planned, diags := organizationPropertiesFromMap(ctx, plan.Properties)
	resp.Diagnostics.Append(diags...)
	previous, diags := organizationPropertiesFromMap(ctx, prior.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, err := r.apply(ctx, previous, planned)
	if err != nil {
		resp.Diagnostics.AddError("Error updating organization properties", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// apply patches the property bag from prior to planned, waits until the
// organization record shows the outcome and returns the state built from that
// record: the service is eventually consistent, so a read straight after the
// write is not trusted.
func (r *organizationPropertiesResource) apply(ctx context.Context, prior, planned map[string]string) (*organizationPropertiesModel, error) {
	oc, name, err := r.organization()
	if err != nil {
		return nil, err
	}
	me, err := r.readMe(ctx)
	if err != nil {
		return nil, err
	}
	if ops := organizationPropertiesPatch(prior, planned); len(ops) > 0 {
		if err := oc.UpdateOrganizationProperties(ctx, name, *me.Id, ops); err != nil {
			return nil, err
		}
	}
	var gone []string
	for k := range prior {
		if _, ok := planned[k]; !ok {
			gone = append(gone, k)
		}
	}
	org, err := r.waiter.until(ctx, r.readMe, func(o *organization.ParentOrganization) bool {
		return organizationPropertiesMatches(o, planned, gone)
	}, "the written properties")
	if err != nil {
		return nil, err
	}
	have, err := organizationPropertiesSelect(org, organizationPropertiesSortedKeys(planned))
	if err != nil {
		return nil, err
	}
	return organizationPropertiesState(*org.Id, have)
}

func (r *organizationPropertiesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state organizationPropertiesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	managed, diags := organizationPropertiesFromMap(ctx, state.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	org, err := r.readMe(ctx)
	if err != nil {
		if organizationPropertiesNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading organization properties", err.Error())
		return
	}
	if !state.ID.IsNull() && state.ID.ValueString() != *org.Id {
		resp.Diagnostics.AddError("Organization changed",
			"The state belongs to a different organization than the one the provider is configured for; the provider must point at the organization that created this resource.")
		return
	}

	// After an import the managed names are not known yet: adopt the whole bag.
	var keys []string
	if !state.Properties.IsNull() {
		keys = organizationPropertiesSortedKeys(managed)
	}
	have, err := organizationPropertiesSelect(org, keys)
	if err != nil {
		resp.Diagnostics.AddError("Error reading organization properties", err.Error())
		return
	}
	if len(have) == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	next, err := organizationPropertiesState(*org.Id, have)
	if err != nil {
		resp.Diagnostics.AddError("Error reading organization properties", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
}

func (r *organizationPropertiesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state organizationPropertiesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	managed, diags := organizationPropertiesFromMap(ctx, state.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	oc, name, err := r.organization()
	if err != nil {
		resp.Diagnostics.AddError("Error deleting organization properties", err.Error())
		return
	}
	org, err := r.readMe(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error deleting organization properties", err.Error())
		return
	}

	// Remove only what is still there: removing a missing name is an error.
	present := map[string]string{}
	for k, v := range managed {
		if _, ok := org.Properties[k]; ok {
			present[k] = v
		}
	}
	ops := organizationPropertiesPatch(present, nil)
	if len(ops) == 0 {
		return
	}
	if err := oc.UpdateOrganizationProperties(ctx, name, *org.Id, ops); err != nil {
		resp.Diagnostics.AddError("Error deleting organization properties", err.Error())
		return
	}
	gone := organizationPropertiesSortedKeys(present)
	if _, err := r.waiter.until(ctx, r.readMe, func(o *organization.ParentOrganization) bool {
		return organizationPropertiesMatches(o, nil, gone)
	}, "the properties removed"); err != nil {
		resp.Diagnostics.AddError("Error deleting organization properties", err.Error())
	}
}

// ImportState imports by organization id. The whole property bag of the
// organization becomes the managed set.
func (r *organizationPropertiesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	org, err := r.readMe(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error importing organization properties", err.Error())
		return
	}
	if req.ID != *org.Id {
		resp.Diagnostics.AddError("Unexpected import id",
			"The import id must be the id of the organization the provider is configured for (see the id of the betterado_client_config data source).")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("properties"), types.MapNull(types.StringType))...)
}

func organizationPropertiesFromMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	out := map[string]string{}
	if m.IsNull() || m.IsUnknown() {
		return out, nil
	}
	diags := m.ElementsAs(ctx, &out, false)
	return out, diags
}

func organizationPropertiesState(id string, props map[string]string) (*organizationPropertiesModel, error) {
	elems := make(map[string]attr.Value, len(props))
	for k, v := range props {
		elems[k] = types.StringValue(v)
	}
	m, diags := types.MapValue(types.StringType, elems)
	if diags.HasError() {
		return nil, errors.New(diags.Errors()[0].Detail())
	}
	return &organizationPropertiesModel{ID: types.StringValue(id), Properties: m}, nil
}
