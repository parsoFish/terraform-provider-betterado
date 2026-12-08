// Package upgradetest drives one resource the way Terraform does after a provider
// upgrade: a state written by an older release is refreshed (Read, against a fake of the
// service) and the same configuration is planned against the refreshed state. An upgrade
// that is safe plans nothing: no change, no replacement, no write the person did not ask for.
//
// It talks to the resource through the framework's own provider server, so schema defaults,
// plan modifiers and ModifyPlan run exactly as in a real plan. Only Terraform core's step
// of building the proposed new state is reproduced here (proposedNew).
package upgradetest

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// Unknown stands for a value that is not known until apply, in a Config or State.
var Unknown = unknownMarker{}

type unknownMarker struct{}

// Case is one upgrade rehearsal of one resource.
type Case struct {
	// NewResource returns the resource exactly as the provider registers it (a service
	// endpoint through its envelope).
	NewResource func() resource.Resource
	// Client is the fake of the service the resource reads through.
	Client *client.AggregatedClient
	// State holds the attributes the older release wrote. Every attribute the case leaves
	// out is null, which is what an attribute the older release did not have holds.
	State map[string]any
	// Config is the configuration as the person wrote it.
	Config map[string]any
}

// Result is what Terraform would show for a Case.
type Result struct {
	Refreshed       tftypes.Value
	Planned         tftypes.Value
	Diffs           []string // attribute paths whose planned value differs from the refreshed state
	RequiresReplace []string
	Errors          []string
	Warnings        []string
}

// Empty reports whether the plan changes nothing and replaces nothing.
func (r Result) Empty() bool {
	return len(r.Diffs) == 0 && len(r.RequiresReplace) == 0 && len(r.Errors) == 0
}

// String describes what the plan would do, for a failure message.
func (r Result) String() string {
	var b strings.Builder
	for _, e := range r.Errors {
		fmt.Fprintf(&b, "error: %s\n", e)
	}
	for _, p := range r.RequiresReplace {
		fmt.Fprintf(&b, "forces replacement: %s\n", p)
	}
	for _, p := range r.Diffs {
		fmt.Fprintf(&b, "differs: %s\n", p)
	}
	return b.String()
}

// AssertEmptyPlan refreshes the state, plans the configuration against it and fails the test
// unless the plan is empty. It returns the result for further assertions.
func AssertEmptyPlan(t *testing.T, c Case) Result {
	t.Helper()
	r := Run(t, c)
	require.True(t, r.Empty(), "the plan of an unchanged configuration against the older state is not empty:\n%s", r)
	return r
}

// Run refreshes the older state and plans the configuration against it.
func Run(t *testing.T, c Case) Result {
	t.Helper()
	h := newHarness(t, c)
	res, _ := h.run(h.value(c.State), h.value(c.Config))
	return res
}

// Settles refreshes and plans like Run, applies what was planned, then refreshes and plans
// again. A first plan may show a change (a state the older release shaped differently); the
// second must be empty, or the diff never settles. The service fake is not changed by the
// apply: it must already answer with what the configuration means.
func Settles(t *testing.T, c Case) (first, second Result) {
	t.Helper()
	ctx := context.Background()
	h := newHarness(t, c)
	config := h.value(c.Config)
	first, applyInput := h.run(h.value(c.State), config)
	require.Empty(t, first.Errors, "the first plan failed")
	if first.Empty() {
		return first, first
	}
	applied, err := h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: h.typeName, PriorState: h.dyn(first.Refreshed), PlannedState: applyInput.plannedState,
		Config: h.dyn(config), PlannedPrivate: applyInput.plannedPrivate,
	})
	require.NoError(t, err)
	first.collect(applied.Diagnostics)
	require.Empty(t, first.Errors, "applying the first plan failed")
	require.NotNil(t, applied.NewState)
	newState, err := applied.NewState.Unmarshal(h.objType)
	require.NoError(t, err)
	second, _ = h.run(newState, config)
	return first, second
}

// AssertCreateSettles creates the configured resource (a plan from no state, then an apply),
// then refreshes and plans again, and fails the test unless that second plan is empty: a
// resource this release wrote itself must not show a change on its next plan. State and Config
// of the Case are used as the configuration only; State is ignored.
func AssertCreateSettles(t *testing.T, c Case) Result {
	t.Helper()
	ctx := context.Background()
	h := newHarness(t, c)
	config := h.value(c.Config)
	nothing := tftypes.NewValue(h.objType, nil)

	plan, err := h.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: h.typeName, PriorState: h.dyn(nothing), ProposedNewState: h.dyn(proposedNew(h.block, nothing, config)), Config: h.dyn(config),
	})
	require.NoError(t, err)
	var res Result
	res.collect(plan.Diagnostics)
	require.Empty(t, res.Errors, "planning the create failed")
	applied, err := h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: h.typeName, PriorState: h.dyn(nothing), PlannedState: plan.PlannedState, Config: h.dyn(config), PlannedPrivate: plan.PlannedPrivate,
	})
	require.NoError(t, err)
	res.collect(applied.Diagnostics)
	require.Empty(t, res.Errors, "applying the create failed")
	require.NotNil(t, applied.NewState)
	created, err := applied.NewState.Unmarshal(h.objType)
	require.NoError(t, err)

	second, _ := h.run(created, config)
	require.True(t, second.Empty(), "the plan after a create is not empty:\n%s", second)
	return second
}

type applyInput struct {
	plannedState   *tfprotov6.DynamicValue
	plannedPrivate []byte
}

// run refreshes prior and plans config against the result.
func (h *harness) run(prior, config tftypes.Value) (Result, applyInput) {
	h.t.Helper()
	ctx := context.Background()
	var res Result
	var in applyInput
	readResp, err := h.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName: h.typeName, CurrentState: h.dyn(prior),
	})
	require.NoError(h.t, err)
	res.collect(readResp.Diagnostics)
	if len(res.Errors) > 0 {
		return res, in
	}
	require.NotNil(h.t, readResp.NewState, "Read returned no state")
	refreshed, err := readResp.NewState.Unmarshal(h.objType)
	require.NoError(h.t, err)
	require.False(h.t, refreshed.IsNull(), "Read removed the resource from state")
	res.Refreshed = refreshed

	validate, err := h.server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
		TypeName: h.typeName, Config: h.dyn(config),
	})
	require.NoError(h.t, err)
	res.collect(validate.Diagnostics)
	if len(res.Errors) > 0 {
		return res, in
	}

	plan, err := h.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         h.typeName,
		PriorState:       h.dyn(refreshed),
		ProposedNewState: h.dyn(proposedNew(h.block, refreshed, config)),
		Config:           h.dyn(config),
		PriorPrivate:     readResp.Private,
	})
	require.NoError(h.t, err)
	res.collect(plan.Diagnostics)
	if len(res.Errors) > 0 {
		return res, in
	}
	in = applyInput{plannedState: plan.PlannedState, plannedPrivate: plan.PlannedPrivate}
	planned, err := plan.PlannedState.Unmarshal(h.objType)
	require.NoError(h.t, err)
	res.Planned = planned
	for _, p := range planProblems(h.block, config, planned) {
		res.Errors = append(res.Errors, "invalid plan (Terraform core would refuse it): "+p)
	}

	diffs, err := planned.Diff(refreshed)
	require.NoError(h.t, err)
	for _, d := range diffs {
		res.Diffs = append(res.Diffs, shortPath(d.Path))
	}
	sort.Strings(res.Diffs)
	for _, p := range plan.RequiresReplace {
		if replaceStands(p, planned, refreshed) {
			res.RequiresReplace = append(res.RequiresReplace, shortPath(p))
		}
	}
	return res, in
}

// replaceStands is Terraform core's test of an attribute a plan asks to replace for: it counts
// only when the attribute's final planned value is not the prior one (a modifier that asked for
// a replacement while the value was still unknown does not, once a later one restored it).
func replaceStands(p *tftypes.AttributePath, planned, prior tftypes.Value) bool {
	plannedAt, _, err1 := tftypes.WalkAttributePath(planned, p)
	priorAt, _, err2 := tftypes.WalkAttributePath(prior, p)
	if err1 != nil || err2 != nil {
		return true
	}
	pv, ok1 := plannedAt.(tftypes.Value)
	rv, ok2 := priorAt.(tftypes.Value)
	if !ok1 || !ok2 {
		return true
	}
	return !pv.IsFullyKnown() || !pv.Equal(rv)
}

// shortPath writes an attribute path as a.b[0].c; the elements of a set are not written out.
func shortPath(p *tftypes.AttributePath) string {
	var b strings.Builder
	for _, step := range p.Steps() {
		switch s := step.(type) {
		case tftypes.AttributeName:
			if b.Len() > 0 {
				b.WriteString(".")
			}
			b.WriteString(string(s))
		case tftypes.ElementKeyInt:
			fmt.Fprintf(&b, "[%d]", int64(s))
		case tftypes.ElementKeyString:
			fmt.Fprintf(&b, "[%q]", string(s))
		default:
			b.WriteString("[...]")
		}
	}
	return b.String()
}

// RefreshedString returns a top-level string attribute of the refreshed state and whether it
// is set (not null).
func (r Result) RefreshedString(t *testing.T, name string) (string, bool) {
	t.Helper()
	require.NotNil(t, r.Refreshed.Type(), "the state was not refreshed")
	attrs := objectValues(r.Refreshed)
	v, ok := attrs[name]
	require.True(t, ok, "no attribute %q", name)
	if v.IsNull() {
		return "", false
	}
	var s string
	require.NoError(t, v.As(&s))
	return s, true
}

// RefreshedBool returns a top-level bool attribute of the refreshed state and whether it is set.
func (r Result) RefreshedBool(t *testing.T, name string) (value, set bool) {
	t.Helper()
	require.NotNil(t, r.Refreshed.Type(), "the state was not refreshed")
	v, ok := objectValues(r.Refreshed)[name]
	require.True(t, ok, "no attribute %q", name)
	if v.IsNull() {
		return false, false
	}
	require.NoError(t, v.As(&value))
	return value, true
}

func (r *Result) collect(diags []*tfprotov6.Diagnostic) {
	for _, d := range diags {
		line := d.Summary
		if d.Detail != "" {
			line += ": " + d.Detail
		}
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			r.Errors = append(r.Errors, line)
		} else {
			r.Warnings = append(r.Warnings, line)
		}
	}
}

// ── the server around the resource ───────────────────────────────────────────

type harness struct {
	t        *testing.T
	server   tfprotov6.ProviderServer
	typeName string
	objType  tftypes.Object
	block    *tfprotov6.SchemaBlock
}

func newHarness(t *testing.T, c Case) *harness {
	t.Helper()
	ctx := context.Background()
	require.NotNil(t, c.NewResource, "Case.NewResource is required")
	var meta resource.MetadataResponse
	c.NewResource().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)

	server := providerserver.NewProtocol6(&testProvider{newResource: c.NewResource, agg: c.Client})()
	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemaResp.Diagnostics)
	rs, ok := schemaResp.ResourceSchemas[meta.TypeName]
	require.True(t, ok, "resource %s is not in the schema", meta.TypeName)
	objType, ok := rs.ValueType().(tftypes.Object)
	require.True(t, ok)

	providerType := schemaResp.Provider.ValueType()
	providerCfg, err := tfprotov6.NewDynamicValue(providerType, tftypes.NewValue(providerType, map[string]tftypes.Value{}))
	require.NoError(t, err)
	cfgResp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerCfg})
	require.NoError(t, err)
	require.Empty(t, cfgResp.Diagnostics)
	return &harness{t: t, server: server, typeName: meta.TypeName, objType: objType, block: rs.Block}
}

type testProvider struct {
	newResource func() resource.Resource
	agg         *client.AggregatedClient
}

func (p *testProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "betterado"
}

func (p *testProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{}
}

func (p *testProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = p.agg
	resp.DataSourceData = p.agg
}

func (p *testProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{p.newResource}
}

func (p *testProvider) DataSources(_ context.Context) []func() datasource.DataSource { return nil }

func (h *harness) dyn(v tftypes.Value) *tfprotov6.DynamicValue {
	h.t.Helper()
	d, err := tfprotov6.NewDynamicValue(h.objType, v)
	require.NoError(h.t, err)
	return &d
}

// value converts Go values to a value of the resource's type; an attribute left out is null.
func (h *harness) value(vals map[string]any) tftypes.Value {
	h.t.Helper()
	for name := range vals {
		_, ok := h.objType.AttributeTypes[name]
		require.True(h.t, ok, "%s has no attribute %q", h.typeName, name)
	}
	v, err := toValue(h.objType, vals)
	require.NoError(h.t, err)
	return v
}

// toValue converts a Go value (string, bool, int, float64, []any, map[string]any, nil, Unknown)
// to a value of the given type. An object attribute that is not in the map is null.
func toValue(typ tftypes.Type, v any) (tftypes.Value, error) {
	switch x := v.(type) {
	case nil:
		return tftypes.NewValue(typ, nil), nil
	case unknownMarker:
		return tftypes.NewValue(typ, tftypes.UnknownValue), nil
	case tftypes.Value:
		return x, nil
	}
	switch t := typ.(type) {
	case tftypes.Object:
		m, ok := v.(map[string]any)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("an object needs a map[string]any, got %T", v)
		}
		for name := range m {
			if _, ok := t.AttributeTypes[name]; !ok {
				return tftypes.Value{}, fmt.Errorf("no attribute %q", name)
			}
		}
		out := make(map[string]tftypes.Value, len(t.AttributeTypes))
		for name, at := range t.AttributeTypes {
			ev, err := toValue(at, m[name])
			if err != nil {
				return tftypes.Value{}, fmt.Errorf("%s: %w", name, err)
			}
			out[name] = ev
		}
		return tftypes.NewValue(t, out), nil
	case tftypes.List, tftypes.Set:
		items, ok := v.([]any)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("a list or set needs a []any, got %T", v)
		}
		var elemType tftypes.Type
		if l, isList := typ.(tftypes.List); isList {
			elemType = l.ElementType
		} else {
			elemType = typ.(tftypes.Set).ElementType
		}
		elems := make([]tftypes.Value, 0, len(items))
		for i, item := range items {
			ev, err := toValue(elemType, item)
			if err != nil {
				return tftypes.Value{}, fmt.Errorf("[%d]: %w", i, err)
			}
			elems = append(elems, ev)
		}
		return tftypes.NewValue(typ, elems), nil
	case tftypes.Map:
		m, ok := v.(map[string]any)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("a map needs a map[string]any, got %T", v)
		}
		out := make(map[string]tftypes.Value, len(m))
		for k, item := range m {
			ev, err := toValue(t.ElementType, item)
			if err != nil {
				return tftypes.Value{}, fmt.Errorf("[%q]: %w", k, err)
			}
			out[k] = ev
		}
		return tftypes.NewValue(t, out), nil
	}
	switch {
	case typ.Is(tftypes.String):
		if str, ok := v.(string); ok {
			return tftypes.NewValue(typ, str), nil
		}
	case typ.Is(tftypes.Bool):
		if b, ok := v.(bool); ok {
			return tftypes.NewValue(typ, b), nil
		}
	case typ.Is(tftypes.Number):
		switch n := v.(type) {
		case int:
			return tftypes.NewValue(typ, big.NewFloat(float64(n))), nil
		case int64:
			return tftypes.NewValue(typ, big.NewFloat(float64(n))), nil
		case float64:
			return tftypes.NewValue(typ, big.NewFloat(n)), nil
		}
	}
	return tftypes.Value{}, fmt.Errorf("cannot make a %s from %T", typ, v)
}
