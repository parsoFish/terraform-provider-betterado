package serviceendpoint

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/statedefaults"
)

// envelopeResource gives a typed service endpoint resource the envelope
// attributes without the resource knowing about them. It calls the typed
// resource with a schema, plan, state and config reduced to the resource's own
// attributes, then adds the envelope attributes to the result. See
// envelope_attributes.go for the attributes and envelope_client.go for how the
// writable ones reach the API and the returned object comes back.

var (
	_ resource.Resource                     = (*envelopeResource)(nil)
	_ resource.ResourceWithConfigure        = (*envelopeResource)(nil)
	_ resource.ResourceWithImportState      = (*envelopeResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*envelopeResource)(nil)
	_ resource.ResourceWithValidateConfig   = (*envelopeResource)(nil)
	_ resource.ResourceWithConfigValidators = (*envelopeResource)(nil)
)

// serviceEndpointPackageSuffix identifies the typed resources by package.
const serviceEndpointPackageSuffix = "/service/serviceendpoint"

// envelopeExcludedTypes are the resources and data sources of this package that
// are not one service endpoint and so carry no envelope.
var envelopeExcludedTypes = map[string]bool{
	"serviceendpoints":                     true,
	"serviceendpoint_types":                true,
	"serviceendpoint_share":                true,
	"serviceendpoint_oauth_configuration":  true,
	"serviceendpoint_oauth_configurations": true,
}

// envelopeDeleteServicePrincipalTypes are the resources that can create a
// service principal in automatic mode, which a deep delete removes again.
var envelopeDeleteServicePrincipalTypes = map[string]bool{
	"serviceendpoint_azurerm": true,
	"serviceendpoint_azurecr": true,
}

// envelopeAppliesTo reports whether a resource or data source of the given
// provider-relative type name (without the provider prefix) in the given Go
// package path carries the envelope.
func envelopeAppliesTo(pkgPath, typeSuffix string) bool {
	return strings.HasSuffix(pkgPath, serviceEndpointPackageSuffix) &&
		strings.HasPrefix(typeSuffix, "serviceendpoint_") &&
		!envelopeExcludedTypes[typeSuffix]
}

func envelopePackageOf(v any) string {
	t := reflect.TypeOf(v)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil {
		return ""
	}
	return t.PkgPath()
}

// WithEnvelopeResources wraps the resource constructors that make service
// endpoints; every other constructor is returned as it is. The provider name is
// the one used for type names.
func WithEnvelopeResources(ctx context.Context, providerTypeName string, ctors []func() resource.Resource) []func() resource.Resource {
	out := make([]func() resource.Resource, 0, len(ctors))
	for _, ctor := range ctors {
		ctor := ctor
		sample := ctor()
		var meta resource.MetadataResponse
		sample.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: providerTypeName}, &meta)
		suffix := strings.TrimPrefix(meta.TypeName, providerTypeName+"_")
		if !envelopeAppliesTo(envelopePackageOf(sample), suffix) {
			out = append(out, ctor)
			continue
		}
		out = append(out, func() resource.Resource {
			return newEnvelopeResource(ctor(), envelopeDeleteServicePrincipalTypes[suffix])
		})
	}
	return out
}

type envelopeResource struct {
	inner                      resource.Resource
	withDeleteServicePrincipal bool

	once        sync.Once
	innerSchema rschema.Schema
	outerSchema rschema.Schema
	extras      []string // attributes the envelope adds (the inner schema's own are left alone)
}

func newEnvelopeResource(inner resource.Resource, withDeleteServicePrincipal bool) *envelopeResource {
	return &envelopeResource{inner: inner, withDeleteServicePrincipal: withDeleteServicePrincipal}
}

// schemas builds the inner and outer schemas once.
func (e *envelopeResource) schemas(ctx context.Context) {
	e.once.Do(func() {
		var resp resource.SchemaResponse
		e.inner.Schema(ctx, resource.SchemaRequest{}, &resp)
		e.innerSchema = resp.Schema

		attrs := make(map[string]rschema.Attribute, len(resp.Schema.Attributes)+16)
		for name, a := range resp.Schema.Attributes {
			attrs[name] = a
		}
		for name, a := range envelopeResourceAttributes(e.withDeleteServicePrincipal) {
			_, inAttrs := resp.Schema.Attributes[name]
			_, inBlocks := resp.Schema.Blocks[name]
			if inAttrs || inBlocks {
				continue // the resource's own attribute wins
			}
			attrs[name] = a
			e.extras = append(e.extras, name)
		}
		outer := resp.Schema
		outer.Attributes = attrs
		e.outerSchema = outer
	})
}

// Unwrap returns the resource the envelope wraps.
func (e *envelopeResource) Unwrap() resource.Resource { return e.inner }

func (e *envelopeResource) hasExtra(name string) bool {
	for _, n := range e.extras {
		if n == name {
			return true
		}
	}
	return false
}

func (e *envelopeResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	e.inner.Metadata(ctx, req, resp)
}

func (e *envelopeResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	e.schemas(ctx)
	resp.Schema = e.outerSchema
}

func (e *envelopeResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if configurable, ok := e.inner.(resource.ResourceWithConfigure); ok {
		if agg, ok := providerAggregatedClient(req.ProviderData); ok {
			req.ProviderData = withEnvelopeClient(agg)
		}
		configurable.Configure(ctx, req, resp)
	}
}

func (e *envelopeResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	v, ok := e.inner.(resource.ResourceWithConfigValidators)
	if !ok {
		return nil
	}
	inner := v.ConfigValidators(ctx)
	out := make([]resource.ConfigValidator, 0, len(inner))
	for _, cv := range inner {
		out = append(out, envelopeConfigValidator{envelope: e, inner: cv})
	}
	return out
}

// envelopeConfigValidator runs a config validator of the typed resource on the
// configuration reduced to the resource's own attributes: a validator that
// decodes the config into the typed model cannot read the envelope attributes.
type envelopeConfigValidator struct {
	envelope *envelopeResource
	inner    resource.ConfigValidator
}

func (v envelopeConfigValidator) Description(ctx context.Context) string {
	return v.inner.Description(ctx)
}

func (v envelopeConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.inner.MarkdownDescription(ctx)
}

func (v envelopeConfigValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	v.envelope.schemas(ctx)
	raw, err := v.envelope.strip(ctx, req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint configuration", err.Error())
		return
	}
	v.inner.ValidateResource(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Raw: raw, Schema: v.envelope.innerSchema}}, resp)
}

func (e *envelopeResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	v, ok := e.inner.(resource.ResourceWithValidateConfig)
	if !ok {
		return
	}
	e.schemas(ctx)
	raw, err := e.strip(ctx, req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint configuration", err.Error())
		return
	}
	v.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Raw: raw, Schema: e.innerSchema}}, resp)
}

// ── tftypes conversion ───────────────────────────────────────────────────────

func (e *envelopeResource) innerType(ctx context.Context) tftypes.Object {
	return e.innerSchema.Type().TerraformType(ctx).(tftypes.Object)
}

func (e *envelopeResource) outerType(ctx context.Context) tftypes.Object {
	return e.outerSchema.Type().TerraformType(ctx).(tftypes.Object)
}

// strip reduces a value of the outer schema to the inner schema.
func (e *envelopeResource) strip(ctx context.Context, raw tftypes.Value) (tftypes.Value, error) {
	innerType := e.innerType(ctx)
	if raw.IsNull() || !raw.IsKnown() {
		if raw.IsNull() {
			return tftypes.NewValue(innerType, nil), nil
		}
		return tftypes.NewValue(innerType, tftypes.UnknownValue), nil
	}
	var all map[string]tftypes.Value
	if err := raw.As(&all); err != nil {
		return tftypes.Value{}, fmt.Errorf("reading the object: %w", err)
	}
	kept := make(map[string]tftypes.Value, len(innerType.AttributeTypes))
	for name := range innerType.AttributeTypes {
		kept[name] = all[name]
	}
	return tftypes.NewValue(innerType, kept), nil
}

// extend adds the envelope attributes to a value of the inner schema, taking
// each from prior when prior has an object and null otherwise; an unknown
// prior value is kept only for a plan (keepUnknown), since state holds none.
func (e *envelopeResource) extend(ctx context.Context, raw tftypes.Value, prior tftypes.Value, keepUnknown bool) (tftypes.Value, error) {
	outerType := e.outerType(ctx)
	if raw.IsNull() {
		return tftypes.NewValue(outerType, nil), nil
	}
	if !raw.IsKnown() {
		return tftypes.NewValue(outerType, tftypes.UnknownValue), nil
	}
	var inner map[string]tftypes.Value
	if err := raw.As(&inner); err != nil {
		return tftypes.Value{}, fmt.Errorf("reading the object: %w", err)
	}
	var priorAttrs map[string]tftypes.Value
	if !prior.IsNull() && prior.IsKnown() {
		if err := prior.As(&priorAttrs); err != nil {
			return tftypes.Value{}, fmt.Errorf("reading the prior object: %w", err)
		}
	}
	all := make(map[string]tftypes.Value, len(outerType.AttributeTypes))
	for name, v := range inner {
		all[name] = v
	}
	for _, name := range e.extras {
		v, ok := priorAttrs[name]
		if !ok || (!v.IsKnown() && !keepUnknown) {
			v = tftypes.NewValue(outerType.AttributeTypes[name], nil)
		}
		all[name] = v
	}
	return tftypes.NewValue(outerType, all), nil
}

func (e *envelopeResource) innerConfig(ctx context.Context, c tfsdk.Config) (tfsdk.Config, error) {
	raw, err := e.strip(ctx, c.Raw)
	return tfsdk.Config{Raw: raw, Schema: e.innerSchema}, err
}

func (e *envelopeResource) innerPlan(ctx context.Context, p tfsdk.Plan) (tfsdk.Plan, error) {
	raw, err := e.strip(ctx, p.Raw)
	return tfsdk.Plan{Raw: raw, Schema: e.innerSchema}, err
}

func (e *envelopeResource) innerState(ctx context.Context, s tfsdk.State) (tfsdk.State, error) {
	raw, err := e.strip(ctx, s.Raw)
	return tfsdk.State{Raw: raw, Schema: e.innerSchema}, err
}

// ── writable values ──────────────────────────────────────────────────────────

// overridesFromPlan reads the writable envelope values of a plan.
func (e *envelopeResource) overridesFromPlan(ctx context.Context, plan tfsdk.Plan) (envelopeOverrides, diag.Diagnostics) {
	var diags diag.Diagnostics
	var o envelopeOverrides
	var owner, smr types.String
	var disabled types.Bool
	if e.hasExtra(envAttrOwner) {
		diags.Append(plan.GetAttribute(ctx, path.Root(envAttrOwner), &owner)...)
		if !owner.IsNull() && !owner.IsUnknown() {
			v := owner.ValueString()
			o.owner = &v
		}
	}
	if e.hasExtra(envAttrIsDisabled) {
		diags.Append(plan.GetAttribute(ctx, path.Root(envAttrIsDisabled), &disabled)...)
		if !disabled.IsNull() && !disabled.IsUnknown() {
			v := disabled.ValueBool()
			o.isDisabled = &v
		}
	}
	if e.hasExtra(envAttrServiceMgmtReference) {
		diags.Append(plan.GetAttribute(ctx, path.Root(envAttrServiceMgmtReference), &smr)...)
		if !smr.IsNull() && !smr.IsUnknown() {
			v := smr.ValueString()
			o.serviceManagementReference = &v
		}
	}
	return o, diags
}

// setEnvelope writes the envelope attributes into state: the object's values
// where it was seen, and the planned values for what a practitioner sets when
// no object was seen. delete_service_principal is not an API field and always
// comes from the plan.
func (e *envelopeResource) setEnvelope(ctx context.Context, state *tfsdk.State, ep *serviceendpoint.ServiceEndpoint, plan *tfsdk.Plan) diag.Diagnostics {
	var diags diag.Diagnostics
	if ep != nil {
		values, d := envelopeValues(ep)
		diags.Append(d...)
		if d.HasError() {
			return diags
		}
		for _, name := range e.extras {
			v, ok := values[name]
			if !ok {
				continue
			}
			if v.IsNull() && plan != nil && envelopeStableAttrs[name] {
				// The plan keeps these from state (UseStateForUnknown); a write
				// response that omits one must not turn it into null.
				if carried, found := e.plannedValue(ctx, plan, name, &diags); found {
					v = carried
				}
			}
			diags.Append(state.SetAttribute(ctx, path.Root(name), v)...)
		}
	}
	if plan == nil {
		return diags
	}
	if e.hasExtra(envAttrDeleteServicePrincipal) {
		var v types.Bool
		diags.Append(plan.GetAttribute(ctx, path.Root(envAttrDeleteServicePrincipal), &v)...)
		if !v.IsUnknown() {
			diags.Append(state.SetAttribute(ctx, path.Root(envAttrDeleteServicePrincipal), v)...)
		}
	}
	if ep != nil {
		return diags
	}
	for _, name := range []string{envAttrOwner, envAttrServiceMgmtReference} {
		var v types.String
		if e.hasExtra(name) {
			diags.Append(plan.GetAttribute(ctx, path.Root(name), &v)...)
			if !v.IsUnknown() {
				diags.Append(state.SetAttribute(ctx, path.Root(name), v)...)
			}
		}
	}
	if e.hasExtra(envAttrIsDisabled) {
		var v types.Bool
		diags.Append(plan.GetAttribute(ctx, path.Root(envAttrIsDisabled), &v)...)
		if !v.IsUnknown() {
			diags.Append(state.SetAttribute(ctx, path.Root(envAttrIsDisabled), v)...)
		}
	}
	return diags
}

// envelopeStableAttrs are the attributes whose planned value is the prior
// state's when unset.
var envelopeStableAttrs = map[string]bool{
	envAttrCreatedBy: true, envAttrCreationDate: true, envAttrOwner: true, envAttrIsDisabled: true,
	envAttrIsShared: true, envAttrReadersGroup: true,
}

// plannedValue returns a known, non-null planned value of an envelope attribute.
func (e *envelopeResource) plannedValue(ctx context.Context, plan *tfsdk.Plan, name string, diags *diag.Diagnostics) (attr.Value, bool) {
	var v attr.Value
	switch e.outerSchema.Attributes[name].GetType().(type) {
	case basetypes.StringType:
		var s types.String
		diags.Append(plan.GetAttribute(ctx, path.Root(name), &s)...)
		v = s
	case basetypes.BoolType:
		var b types.Bool
		diags.Append(plan.GetAttribute(ctx, path.Root(name), &b)...)
		v = b
	case basetypes.ObjectType:
		var o types.Object
		diags.Append(plan.GetAttribute(ctx, path.Root(name), &o)...)
		v = o
	default:
		return nil, false
	}
	if v.IsNull() || v.IsUnknown() {
		return nil, false
	}
	return v, true
}

// nullUnknownExtras turns any envelope attribute still unknown after a write
// into null: state may not hold unknown values.
func (e *envelopeResource) nullUnknownExtras(ctx context.Context, raw tftypes.Value) (tftypes.Value, error) {
	if raw.IsNull() || !raw.IsKnown() {
		return raw, nil
	}
	outerType := e.outerType(ctx)
	var all map[string]tftypes.Value
	if err := raw.As(&all); err != nil {
		return raw, fmt.Errorf("reading the object: %w", err)
	}
	for _, name := range e.extras {
		if v, ok := all[name]; ok && !v.IsKnown() {
			all[name] = tftypes.NewValue(outerType.AttributeTypes[name], nil)
		}
	}
	return tftypes.NewValue(outerType, all), nil
}

// envelopeProviderOnlyAttributes are the attributes of a service endpoint that the service has no
// field for: delete_service_principal is a flag of the provider and the Azure ML workspace pair is
// not returned as an attribute of its own.
var envelopeProviderOnlyAttributes = []string{
	"delete_service_principal", "azurerm_ml_workspace_location", "azurerm_ml_workspace_name",
}

// ── CRUD ─────────────────────────────────────────────────────────────────────

func (e *envelopeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	e.schemas(ctx)
	call := &envelopeCall{}
	ctx = withEnvelopeCall(ctx, call)
	overrides, diags := e.overridesFromPlan(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	call.overrides = overrides

	config, err1 := e.innerConfig(ctx, req.Config)
	plan, err2 := e.innerPlan(ctx, req.Plan)
	state, err3 := e.innerState(ctx, resp.State)
	if err := firstError(err1, err2, err3); err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint create", err.Error())
		return
	}
	innerResp := resource.CreateResponse{State: state, Private: resp.Private}
	e.inner.Create(ctx, resource.CreateRequest{Config: config, Plan: plan, ProviderMeta: req.ProviderMeta}, &innerResp)
	resp.Diagnostics.Append(innerResp.Diagnostics...)
	resp.Private = innerResp.Private
	e.finishWrite(ctx, call, &req.Plan, tftypes.NewValue(tftypes.Object{}, nil), innerResp.State.Raw, &resp.State, &resp.Diagnostics)
}

func (e *envelopeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	e.schemas(ctx)
	call := &envelopeCall{}
	ctx = withEnvelopeCall(ctx, call)
	state, err := e.innerState(ctx, req.State)
	if err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint read", err.Error())
		return
	}
	innerResp := resource.ReadResponse{State: state, Private: resp.Private}
	e.inner.Read(ctx, resource.ReadRequest{State: state, ProviderMeta: req.ProviderMeta, Private: req.Private}, &innerResp)
	resp.Diagnostics.Append(innerResp.Diagnostics...)
	resp.Private = innerResp.Private
	if resp.Diagnostics.HasError() {
		return
	}
	if innerResp.State.Raw.IsNull() {
		resp.State.RemoveResource(ctx)
		return
	}
	raw, err := e.extend(ctx, innerResp.State.Raw, req.State.Raw, false)
	if err != nil {
		resp.Diagnostics.AddError("Internal error building the service endpoint state", err.Error())
		return
	}
	resp.State.Raw = raw
	resp.Diagnostics.Append(e.setEnvelope(ctx, &resp.State, call.captured(), nil)...)
	// A flag only the provider holds is null in a state written before it existed and the service
	// returns nothing for it: give it the value a new connection has, so the first plan after an
	// upgrade is empty. Nothing else is filled: what the service can report keeps what it reported.
	resp.Diagnostics.Append(statedefaults.FillNull(ctx, &resp.State, envelopeProviderOnlyAttributes...)...)
}

func (e *envelopeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	e.schemas(ctx)
	call := &envelopeCall{}
	ctx = withEnvelopeCall(ctx, call)
	overrides, diags := e.overridesFromPlan(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	call.overrides = overrides

	config, err1 := e.innerConfig(ctx, req.Config)
	plan, err2 := e.innerPlan(ctx, req.Plan)
	prior, err3 := e.innerState(ctx, req.State)
	state, err4 := e.innerState(ctx, resp.State)
	if err := firstError(err1, err2, err3, err4); err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint update", err.Error())
		return
	}
	innerResp := resource.UpdateResponse{State: state, Private: resp.Private}
	e.inner.Update(ctx, resource.UpdateRequest{Config: config, Plan: plan, State: prior, ProviderMeta: req.ProviderMeta, Private: req.Private}, &innerResp)
	resp.Diagnostics.Append(innerResp.Diagnostics...)
	resp.Private = innerResp.Private
	e.finishWrite(ctx, call, &req.Plan, req.State.Raw, innerResp.State.Raw, &resp.State, &resp.Diagnostics)
}

// finishWrite builds the outer state after a create or update from what the
// resource stored and the object the API returned, and reports a write that
// did not become ready.
func (e *envelopeResource) finishWrite(ctx context.Context, call *envelopeCall, plan *tfsdk.Plan, prior tftypes.Value, innerRaw tftypes.Value, state *tfsdk.State, diags *diag.Diagnostics) {
	if innerRaw.IsNull() {
		return // the resource stored nothing (it failed): nothing to extend
	}
	raw, err := e.extend(ctx, innerRaw, prior, false)
	if err != nil {
		diags.AddError("Internal error building the service endpoint state", err.Error())
		return
	}
	state.Raw = raw
	diags.Append(e.setEnvelope(ctx, state, call.captured(), plan)...)
	if cleaned, err := e.nullUnknownExtras(ctx, state.Raw); err != nil {
		diags.AddError("Internal error building the service endpoint state", err.Error())
	} else {
		state.Raw = cleaned
	}
	if notReady := call.notReadyError(); notReady != nil {
		diags.AddError("Service endpoint is not ready", notReady.Error())
	}
}

func (e *envelopeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	e.schemas(ctx)
	call := &envelopeCall{}
	if e.hasExtra(envAttrDeleteServicePrincipal) {
		var deep types.Bool
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(envAttrDeleteServicePrincipal), &deep)...)
		call.deep = deep.ValueBool()
	}
	ctx = withEnvelopeCall(ctx, call)
	state, err := e.innerState(ctx, req.State)
	if err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint delete", err.Error())
		return
	}
	innerResp := resource.DeleteResponse{State: state, Private: resp.Private}
	e.inner.Delete(ctx, resource.DeleteRequest{State: state, ProviderMeta: req.ProviderMeta, Private: req.Private}, &innerResp)
	resp.Diagnostics.Append(innerResp.Diagnostics...)
	resp.Private = innerResp.Private
}

func (e *envelopeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importer, ok := e.inner.(resource.ResourceWithImportState)
	if !ok {
		resp.Diagnostics.AddError("Import not supported", "This resource cannot be imported.")
		return
	}
	e.schemas(ctx)
	state, err := e.innerState(ctx, resp.State)
	if err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint import", err.Error())
		return
	}
	innerResp := resource.ImportStateResponse{State: state, Private: resp.Private}
	importer.ImportState(ctx, req, &innerResp)
	resp.Diagnostics.Append(innerResp.Diagnostics...)
	resp.Private = innerResp.Private
	if innerResp.State.Raw.IsNull() {
		return
	}
	raw, err := e.extend(ctx, innerResp.State.Raw, tftypes.NewValue(tftypes.Object{}, nil), false)
	if err != nil {
		resp.Diagnostics.AddError("Internal error building the imported service endpoint state", err.Error())
		return
	}
	resp.State.Raw = raw
	if e.hasExtra(envAttrDeleteServicePrincipal) {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(envAttrDeleteServicePrincipal), false)...)
	}
}

func (e *envelopeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	modifier, ok := e.inner.(resource.ResourceWithModifyPlan)
	if !ok {
		return
	}
	e.schemas(ctx)
	config, err1 := e.innerConfig(ctx, req.Config)
	plan, err2 := e.innerPlan(ctx, req.Plan)
	state, err3 := e.innerState(ctx, req.State)
	if err := firstError(err1, err2, err3); err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint plan", err.Error())
		return
	}
	innerResp := resource.ModifyPlanResponse{Plan: plan, RequiresReplace: resp.RequiresReplace, Private: resp.Private}
	modifier.ModifyPlan(ctx, resource.ModifyPlanRequest{
		Config: config, Plan: plan, State: state, ProviderMeta: req.ProviderMeta, Private: req.Private,
		ClientCapabilities: req.ClientCapabilities,
	}, &innerResp)
	resp.Diagnostics.Append(innerResp.Diagnostics...)
	resp.RequiresReplace = innerResp.RequiresReplace
	resp.Private = innerResp.Private
	resp.Deferred = innerResp.Deferred
	if resp.Diagnostics.HasError() || innerResp.Plan.Raw.IsNull() {
		return
	}
	// The resource's own attributes come back from it; the envelope's stay as planned.
	raw, err := e.extend(ctx, innerResp.Plan.Raw, req.Plan.Raw, true)
	if err != nil {
		resp.Diagnostics.AddError("Internal error applying the service endpoint plan", err.Error())
		return
	}
	resp.Plan.Raw = raw
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
