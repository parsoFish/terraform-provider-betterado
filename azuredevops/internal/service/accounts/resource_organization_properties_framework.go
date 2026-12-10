package accounts

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

// organizationPropertiesNameRE accepts any property name without a comma: names
// are sent to the service comma-separated when read back.
var organizationPropertiesNameRE = regexp.MustCompile(`^[^,]+$`)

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
		waiter: organizationPropertiesWaiter{}, // the retry package's defaults
	}
}

type organizationPropertiesModel struct {
	ID         types.String `tfsdk:"id"`
	Scope      types.String `tfsdk:"scope"`
	Properties types.Map    `tfsdk:"properties"`
}

func (r *organizationPropertiesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_properties"
}

func (r *organizationPropertiesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages properties of the Azure DevOps organization the provider is configured for. " +
			"Creating the resource adopts the listed names: what the organization holds for each name is recorded, and destroying the resource puts the recorded values back and removes only the names the organization did not hold before. " +
			"An imported resource has no record, so destroying it leaves the properties as they are. " +
			"The recorded prior values are kept in the resource's state (as private data) until it is destroyed. " +
			"Only the properties listed here are managed: other properties are left alone. " +
			"The service has no route to read a property bag, so each listed property is read back from the organization record by name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The id of the record the properties belong to (see scope).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"scope": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(string(organization.ScopeOrganization)),
				Description: "The record the properties belong to: `organization` (the default) is the parent organization record the signed-in account belongs to, " +
					"`collection` is the Azure DevOps organization itself. Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.OneOf(string(organization.ScopeOrganization), string(organization.ScopeCollection)),
				},
			},
			"properties": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The properties to set, by name; the values are strings. Setting a name that already exists replaces its value.",
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1), stringvalidator.RegexMatches(organizationPropertiesNameRE, "a property name cannot contain a comma")),
					mapvalidator.NoNullValues(),
					organizationPropertiesUniqueNames{},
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

// record reads the record of the scope with the named properties.
func (r *organizationPropertiesResource) record(ctx context.Context, scope organization.Scope, names []string) (*organization.Record, error) {
	oc, name, err := r.organization()
	if err != nil {
		return nil, err
	}
	rec, err := oc.GetRecord(ctx, name, scope, names)
	if err != nil {
		return nil, fmt.Errorf("reading the %s record: %w", scope, err)
	}
	if rec == nil || rec.Id == nil || *rec.Id == "" {
		return nil, fmt.Errorf("the %s record carries no id", scope)
	}
	return rec, nil
}

// recordReader is the read the waiter repeats.
func (r *organizationPropertiesResource) recordReader(scope organization.Scope, names []string) func(context.Context) (*organization.Record, error) {
	return func(ctx context.Context) (*organization.Record, error) { return r.record(ctx, scope, names) }
}

// organizationPropertiesMatches reports whether every name of want has the wanted
// value on the record, and none of the names in gone is on it.
func organizationPropertiesMatches(rec *organization.Record, want map[string]string, gone []string) bool {
	have, err := organizationPropertiesSelect(rec, organizationPropertiesSortedKeys(want))
	if err != nil {
		return false
	}
	for k, v := range want {
		if got, ok := have[k]; !ok || got != v {
			return false
		}
	}
	for _, k := range gone {
		if _, present := organizationPropertiesLookup(rec, k); present {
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

	// The organization always has a property bag, and a managed name may
	// already be in it: record what it holds for those names before the write.
	scope := organization.Scope(plan.Scope.ValueString())
	resp.Diagnostics.Append(r.recordAdopted(ctx, resp.Private, scope, organizationPropertiesSortedKeys(planned))...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Once the write is accepted the resource is tracked, even when waiting for
	// the record to show it fails.
	keep := func(id string) {
		kept, err := organizationPropertiesState(id, scope, planned)
		if err != nil {
			resp.Diagnostics.AddError("Error keeping organization properties in state", err.Error())
			return
		}
		resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, kept)...)
	}
	state, err := r.apply(ctx, scope, nil, planned, keep)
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

	// Names the configuration adds now are adopted like the first ones.
	resp.Diagnostics.Append(r.recordAdded(ctx, resp.Private, organization.Scope(plan.Scope.ValueString()), organizationPropertiesSortedKeys(planned))...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, organization.Scope(plan.Scope.ValueString()), previous, planned, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error updating organization properties", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// apply patches the property bag from prior to planned (calling written, when
// given, as soon as the service accepted the patch), waits until the record
// shows the outcome and returns the state built from that record: the service is
// eventually consistent, so a read straight after the write is not trusted.
func (r *organizationPropertiesResource) apply(ctx context.Context, scope organization.Scope, prior, planned map[string]string, written func(id string)) (*organizationPropertiesModel, error) {
	oc, name, err := r.organization()
	if err != nil {
		return nil, err
	}
	names := organizationPropertiesSortedKeys(planned)
	var gone []string
	for k := range prior {
		if _, ok := planned[k]; !ok {
			gone = append(gone, k)
		}
	}
	sort.Strings(gone)

	current, err := r.record(ctx, scope, nil)
	if err != nil {
		return nil, err
	}
	if ops := organizationPropertiesPatch(prior, planned); len(ops) > 0 {
		if err := oc.UpdateProperties(ctx, name, scope, *current.Id, ops); err != nil {
			return nil, err
		}
		if written != nil {
			written(*current.Id)
		}
	}
	rec, err := r.waiter.until(ctx, r.recordReader(scope, append(append([]string{}, names...), gone...)), func(o *organization.Record) bool {
		return organizationPropertiesMatches(o, planned, gone)
	}, "the written properties")
	if err != nil {
		return nil, err
	}
	have, err := organizationPropertiesSelect(rec, names)
	if err != nil {
		return nil, err
	}
	return organizationPropertiesState(*rec.Id, scope, have)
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

	scope := organization.Scope(state.Scope.ValueString())
	names := organizationPropertiesSortedKeys(managed)
	// A refresh trusts nothing a single read says: the service answers from replicas that catch up
	// one at a time, and a stale read would plan a change that was already made.
	rec, err := r.waiter.until(ctx, r.recordReader(scope, names), nil, "the same properties")
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading organization properties", err.Error())
		return
	}
	if state.ID.ValueString() != *rec.Id {
		resp.Diagnostics.AddError("Organization changed",
			"The state belongs to a different organization than the one the provider is configured for; the provider must point at the organization that created this resource.")
		return
	}

	have, err := organizationPropertiesSelect(rec, names)
	if err != nil {
		resp.Diagnostics.AddError("Error reading organization properties", err.Error())
		return
	}
	if len(have) == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	next, err := organizationPropertiesState(*rec.Id, scope, have)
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
	resp.Diagnostics.Append(r.restorePrior(ctx, req.Private, organization.Scope(state.Scope.ValueString()), organizationPropertiesSortedKeys(managed))...)
}

// ImportState imports by "<record id>/<name>[,<name>...]": the service cannot list
// a property bag (it holds organization policies too), so the import names the
// properties to manage. The record id says which scope: it is the id of the
// parent organization record or of the collection record.
func (r *organizationPropertiesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	recordID, names, err := organizationPropertiesImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Error importing organization properties", err.Error())
		return
	}
	var scope organization.Scope
	for _, candidate := range []organization.Scope{organization.ScopeOrganization, organization.ScopeCollection} {
		rec, err := r.record(ctx, candidate, nil)
		if err != nil {
			resp.Diagnostics.AddError("Error importing organization properties", err.Error())
			return
		}
		if *rec.Id == recordID {
			scope = candidate
			break
		}
	}
	if scope == "" {
		resp.Diagnostics.AddError("Unexpected import id",
			"The id before the first / must be the id of the organization record or of the collection record of the organization the provider is configured for.")
		return
	}

	// The values are read by the Read that follows; placeholders carry the names.
	placeholders := make(map[string]string, len(names))
	for _, n := range names {
		placeholders[n] = ""
	}
	state, err := organizationPropertiesState(recordID, scope, placeholders)
	if err != nil {
		resp.Diagnostics.AddError("Error importing organization properties", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func organizationPropertiesFromMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	out := map[string]string{}
	if m.IsNull() || m.IsUnknown() {
		return out, nil
	}
	diags := m.ElementsAs(ctx, &out, false)
	return out, diags
}

func organizationPropertiesState(id string, scope organization.Scope, props map[string]string) (*organizationPropertiesModel, error) {
	elems := make(map[string]attr.Value, len(props))
	for k, v := range props {
		elems[k] = types.StringValue(v)
	}
	m, diags := types.MapValue(types.StringType, elems)
	if diags.HasError() {
		return nil, errors.New(diags.Errors()[0].Detail())
	}
	return &organizationPropertiesModel{ID: types.StringValue(id), Scope: types.StringValue(string(scope)), Properties: m}, nil
}

// organizationPropertiesUniqueNames rejects two names that differ only in case:
// the service treats them as one property.
type organizationPropertiesUniqueNames struct{}

func (organizationPropertiesUniqueNames) Description(context.Context) string {
	return "property names must be unique ignoring case"
}

func (v organizationPropertiesUniqueNames) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (organizationPropertiesUniqueNames) ValidateMap(_ context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	seen := map[string]string{}
	for k := range req.ConfigValue.Elements() {
		folded := strings.ToLower(k)
		if other, dup := seen[folded]; dup {
			resp.Diagnostics.AddAttributeError(req.Path, "Duplicate property name",
				fmt.Sprintf("The names %q and %q differ only in case; the service treats them as one property.", other, k))
			return
		}
		seen[folded] = k
	}
}
