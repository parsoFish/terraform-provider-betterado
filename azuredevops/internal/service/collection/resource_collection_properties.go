package collection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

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

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

const (
	collectionPropertiesOpAdd    = "add"
	collectionPropertiesOpRemove = "remove"
)

var (
	_ resource.Resource                = &collectionPropertiesResource{}
	_ resource.ResourceWithConfigure   = &collectionPropertiesResource{}
	_ resource.ResourceWithImportState = &collectionPropertiesResource{}
)

// collectionPropertiesResource implements betterado_collection_properties: a set
// of properties on the organization's (collection's) property bag. The
// properties route is PATCH-only, so the bag is read back from the collection
// record; only the keys this resource manages are tracked, others are left alone.
type collectionPropertiesResource struct {
	collections orgcollection.Client
	settle      collectionSettle
}

// NewCollectionPropertiesResource returns a new framework resource for betterado_collection_properties.
func NewCollectionPropertiesResource() resource.Resource {
	return &collectionPropertiesResource{}
}

// collectionPropertiesModel is the Terraform state of betterado_collection_properties.
type collectionPropertiesModel struct {
	ID           types.String `tfsdk:"id"`
	CollectionID types.String `tfsdk:"collection_id"`
	Properties   types.Map    `tfsdk:"properties"`
}

func (r *collectionPropertiesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_collection_properties"
}

func (r *collectionPropertiesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages properties in the property bag of the Azure DevOps organization (collection) the provider's credentials belong to. " +
			"Creating the resource adopts the bag: what it holds for each listed key is recorded, and destroying the resource puts the recorded values back (as strings) and removes only the keys the bag did not hold before. " +
			"An imported resource has no record, so destroying it leaves the properties as they are. " +
			"The recorded prior values are kept in the resource's state (as private data) until it is destroyed. " +
			"Only the keys listed in `properties` are managed; other properties in the bag (the organization's own policy settings live there) are left alone. " +
			"The service treats keys case-insensitively and stores them with the first letter upper-cased; the keys stay as configured here. " +
			"Import by `<collection id>/<key>[,<key>...]`: only the named keys are managed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The collection id (the same as `collection_id`).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"collection_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the collection. Defaults to the collection the provider's credentials belong to. Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"properties": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The properties to set, key to string value.",
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1)),
				},
			},
		},
	}
}

func (r *collectionPropertiesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c, ok := collectionConfigure(req.ProviderData, &resp.Diagnostics); ok {
		r.collections = c
	}
}

// collectionPropertyPointer is the JSON Pointer of a property key (RFC 6901 escaping).
func collectionPropertyPointer(key string) string {
	return "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

// collectionPropertyString renders a property-bag value as a string: a string as
// is, a typed wrapper by its `$value`, anything else as JSON.
func collectionPropertyString(v interface{}) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]interface{}:
		if inner, ok := t["$value"]; ok {
			return collectionPropertyString(inner)
		}
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(encoded)
}

// collectionPropertiesDiff builds the JSON Patch operations that take the bag
// from prior to planned: an "add" (an upsert on a property bag) for every new or
// changed key and a "remove" for every key no longer planned. Ordered by key.
func collectionPropertiesDiff(prior, planned map[string]string) []orgcollection.PropertyPatchOperation {
	var ops []orgcollection.PropertyPatchOperation
	for _, key := range collectionSortedKeys(planned) {
		if old, ok := prior[key]; !ok || old != planned[key] {
			ops = append(ops, orgcollection.PropertyPatchOperation{Op: collectionPropertiesOpAdd, Path: collectionPropertyPointer(key), Value: planned[key]})
		}
	}
	for _, key := range collectionSortedKeys(prior) {
		if _, ok := planned[key]; !ok {
			ops = append(ops, orgcollection.PropertyPatchOperation{Op: collectionPropertiesOpRemove, Path: collectionPropertyPointer(key)})
		}
	}
	return ops
}

func collectionSortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// bag reads the property bag as strings, keyed by the lower-cased property name
// (the service treats names case-insensitively), with the collection id.
func (r *collectionPropertiesResource) bag(ctx context.Context) (string, map[string]string, error) {
	id, bag, _, err := r.bagSpelled(ctx)
	return id, bag, err
}

// bagSpelled is bag with the spelling the service stores for each name, by lower-cased name.
func (r *collectionPropertiesResource) bagSpelled(ctx context.Context) (string, map[string]string, map[string]string, error) {
	own, err := r.collections.GetCollectionWithProperties(ctx)
	if err != nil {
		return "", nil, nil, err
	}
	bag := make(map[string]string, len(own.Properties))
	spelled := make(map[string]string, len(own.Properties))
	for k, v := range own.Properties {
		bag[strings.ToLower(k)] = collectionPropertyString(v)
		spelled[strings.ToLower(k)] = k
	}
	return own.ID, bag, spelled, nil
}

// collectionPropertiesConfirmTimeout bounds how long a refresh keeps reading
// while the bag does not yet show what state records: the service answers from
// replicas that lag a write, and a lagging replica was seen to serve a bag without
// the keys for longer than twelve seconds after a write that had already been
// confirmed. A key that stays absent for the whole window is gone.
const collectionPropertiesConfirmTimeout = 60 * time.Second

// collectionPropertiesShown reports whether the bag shows every managed key with
// the value state records. An empty recorded value is the placeholder an import
// leaves, which any present value satisfies.
func collectionPropertiesShown(bag, managed map[string]string) bool {
	for k, want := range managed {
		got, ok := bag[strings.ToLower(k)]
		if !ok || (want != "" && got != want) {
			return false
		}
	}
	return true
}

// confirmed reads the bag until it shows every managed key at the value state
// records, or the confirm window ends, and returns the last read. Keys still
// missing then are gone, and values still different are drift.
func (r *collectionPropertiesResource) confirmed(ctx context.Context, managed map[string]string) (string, map[string]string, error) {
	cfg := r.settle
	if cfg.timeout == 0 || cfg.timeout > collectionPropertiesConfirmTimeout {
		cfg.timeout = collectionPropertiesConfirmTimeout
	}
	var id string
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     "the property bag to show every managed key",
		Timeout:  cfg.timeout,
		Interval: cfg.interval,
	}, func(ctx context.Context) (map[string]string, bool, error) {
		var bag map[string]string
		var err error
		id, bag, err = r.bag(ctx)
		if err != nil {
			return nil, false, err
		}
		return bag, collectionPropertiesShown(bag, managed), nil
	})
	// Running out of the confirm window is not an error: what is still different is drift.
	if retry.IsTimeout(err) && !retry.ContextEnded(err) {
		return id, got, nil
	}
	if err != nil {
		return "", nil, err
	}
	return id, got, nil
}

// settled waits until the bag shows wanted for every key in want and none of the
// keys in gone, and returns the bag that did.
func (r *collectionPropertiesResource) settled(ctx context.Context, want map[string]string, gone []string) (map[string]string, error) {
	var last map[string]string
	err := collectionWaitUntil(ctx, r.settle, "the property bag to reflect the write", func(ctx context.Context) (bool, error) {
		_, bag, err := r.bag(ctx)
		if err != nil {
			return false, fmt.Errorf("reading the collection property bag: %w", err)
		}
		last = bag
		for k, v := range want {
			if got, ok := bag[strings.ToLower(k)]; !ok || got != v {
				return false, nil
			}
		}
		for _, k := range gone {
			if _, ok := bag[strings.ToLower(k)]; ok {
				return false, nil
			}
		}
		return true, nil
	})
	return last, err
}

func collectionMapFromTypes(ctx context.Context, m types.Map) (map[string]string, error) {
	out := map[string]string{}
	if m.IsNull() || m.IsUnknown() {
		return out, nil
	}
	diags := m.ElementsAs(ctx, &out, false)
	if diags.HasError() {
		return nil, fmt.Errorf("reading properties: %s", diags.Errors()[0].Detail())
	}
	return out, nil
}

// collectionSubset returns the entries of bag (keyed by lower-cased name) for the
// given keys, under the spelling the keys have.
func collectionSubset(bag map[string]string, keys map[string]string) map[string]string {
	out := make(map[string]string, len(keys))
	for k := range keys {
		if v, ok := bag[strings.ToLower(k)]; ok {
			out[k] = v
		}
	}
	return out
}

// collectionPropertiesState builds the state model for a collection and its managed properties.
func collectionPropertiesState(collectionID string, props map[string]string) (collectionPropertiesModel, diag.Diagnostics) {
	elements := make(map[string]attr.Value, len(props))
	for k, v := range props {
		elements[k] = types.StringValue(v)
	}
	value, diags := types.MapValue(types.StringType, elements)
	return collectionPropertiesModel{
		ID:           types.StringValue(collectionID),
		CollectionID: types.StringValue(collectionID),
		Properties:   value,
	}, diags
}

func (r *collectionPropertiesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !collectionReady(r.collections, "betterado_collection_properties", &resp.Diagnostics) {
		return
	}
	var plan collectionPropertiesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planned, err := collectionMapFromTypes(ctx, plan.Properties)
	if err != nil {
		resp.Diagnostics.AddError("Invalid properties", err.Error())
		return
	}
	collectionID, err := collectionOwnID(ctx, r.collections, plan.CollectionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Resolving the collection failed", err.Error())
		return
	}
	// The properties may already be in the bag: record what it holds for the
	// managed names before the write, so that destroy can put it back.
	_, current, spelled, err := r.bagSpelled(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading the collection property bag before setting it failed", err.Error())
		return
	}
	resp.Diagnostics.Append(r.recordNames(ctx, resp.Private, planned, current, spelled)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.collections.PatchProperties(ctx, collectionID, collectionPropertiesDiff(nil, planned)); err != nil {
		resp.Diagnostics.AddError("Setting the collection properties failed", err.Error())
		return
	}
	// The write is accepted: keep the resource (and its record) tracked even
	// when waiting for the bag to show it fails.
	kept, diags := collectionPropertiesState(collectionID, planned)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &kept)...)
	if resp.Diagnostics.HasError() {
		return
	}
	bag, err := r.settled(ctx, planned, nil)
	if err != nil {
		resp.Diagnostics.AddError("The collection properties did not settle after create", err.Error())
		return
	}
	state, diags := collectionPropertiesState(collectionID, collectionSubset(bag, planned))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *collectionPropertiesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !collectionReady(r.collections, "betterado_collection_properties", &resp.Diagnostics) {
		return
	}
	var prior collectionPropertiesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	managed, err := collectionMapFromTypes(ctx, prior.Properties)
	if err != nil {
		resp.Diagnostics.AddError("Invalid state", err.Error())
		return
	}
	collectionID, bag, err := r.confirmed(ctx, managed)
	if err != nil {
		resp.Diagnostics.AddError("Reading the collection property bag failed", err.Error())
		return
	}
	if want := prior.ID.ValueString(); want != "" && !strings.EqualFold(want, collectionID) {
		resp.Diagnostics.AddError("Reading the collection property bag failed", fmt.Sprintf("collection %q is not the collection of the provider's credentials: %s", want, errCollectionNotOwn))
		return
	}
	props := collectionSubset(bag, managed)
	if len(props) == 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	state, diags := collectionPropertiesState(collectionID, props)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *collectionPropertiesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !collectionReady(r.collections, "betterado_collection_properties", &resp.Diagnostics) {
		return
	}
	var plan, prior collectionPropertiesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planned, err := collectionMapFromTypes(ctx, plan.Properties)
	if err != nil {
		resp.Diagnostics.AddError("Invalid properties", err.Error())
		return
	}
	previous, err := collectionMapFromTypes(ctx, prior.Properties)
	if err != nil {
		resp.Diagnostics.AddError("Invalid state", err.Error())
		return
	}
	collectionID := prior.ID.ValueString()
	// Names the configuration adds now are adopted like the first ones.
	resp.Diagnostics.Append(r.recordAdded(ctx, resp.Private, planned)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if ops := collectionPropertiesDiff(previous, planned); len(ops) > 0 {
		if err := r.collections.PatchProperties(ctx, collectionID, ops); err != nil {
			resp.Diagnostics.AddError("Updating the collection properties failed", err.Error())
			return
		}
	}
	var dropped []string
	for k := range previous {
		if _, ok := planned[k]; !ok {
			dropped = append(dropped, k)
		}
	}
	bag, err := r.settled(ctx, planned, dropped)
	if err != nil {
		resp.Diagnostics.AddError("The collection properties did not settle after update", err.Error())
		return
	}
	state, diags := collectionPropertiesState(collectionID, collectionSubset(bag, planned))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *collectionPropertiesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !collectionReady(r.collections, "betterado_collection_properties", &resp.Diagnostics) {
		return
	}
	var prior collectionPropertiesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	managed, err := collectionMapFromTypes(ctx, prior.Properties)
	if err != nil {
		resp.Diagnostics.AddError("Invalid state", err.Error())
		return
	}
	if len(managed) == 0 {
		return
	}
	resp.Diagnostics.Append(r.restorePrior(ctx, req.Private, prior.ID.ValueString(), managed)...)
}

func (r *collectionPropertiesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	collectionID, keys, err := collectionPropertiesParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	// The values are placeholders: the refresh that follows reads them from the bag.
	elements := make(map[string]attr.Value, len(keys))
	for _, k := range keys {
		elements[k] = types.StringValue("")
	}
	managed, diags := types.MapValue(types.StringType, elements)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), collectionID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("collection_id"), collectionID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("properties"), managed)...)
}

// collectionPropertiesParseImportID splits "<collection id>/<key>[,<key>...]".
func collectionPropertiesParseImportID(id string) (string, []string, error) {
	const usage = "the import ID is `<collection id>/<key>[,<key>...]`: the collection id of the provider's organization and the property keys to manage"
	collectionID, rest, ok := strings.Cut(id, "/")
	if !ok || strings.TrimSpace(collectionID) == "" || strings.TrimSpace(rest) == "" {
		return "", nil, errors.New(usage)
	}
	var keys []string
	for _, k := range strings.Split(rest, ",") {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return "", nil, errors.New(usage)
	}
	return collectionID, keys, nil
}
