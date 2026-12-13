// Package statedefaults completes a refreshed state for the attributes only the provider knows.
//
// A schema default makes the plan of an attribute that the configuration leaves out equal to the
// default. A state written before the attribute existed holds null there, and a Read that takes
// the value from the service (rather than from the plan) has nothing to put in its place for a
// flag the service does not store: the first plan after an upgrade then shows an update of every
// resource that has such a flag. FillNull gives the null attribute the value a new resource would
// have been given, so the first plan is empty.
//
// A value the service did return is never touched, and neither is a value that differs from the
// default: only null is replaced, so a real difference between configuration and service still
// shows. Only the attributes a caller names are completed, and a caller names only those the
// service cannot report (a flag of the provider): an attribute the service can return keeps what
// it returned, null included, or a difference between configuration and service would be hidden.
package statedefaults

import (
	"context"
	"fmt"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// FillNull replaces a null attribute of the state with its schema default, for the top-level
// attributes named in only (and the attributes nested in them). Every other attribute is left as
// it is. A state that is null (a resource removed from state) is left as it is.
func FillNull(ctx context.Context, state *tfsdk.State, only ...string) diag.Diagnostics {
	var diags diag.Diagnostics
	if state == nil || state.Raw.Type() == nil || state.Raw.IsNull() || !state.Raw.IsKnown() {
		return diags
	}
	filled, err := tftypes.Transform(state.Raw, func(p *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
		if !v.IsNull() || len(p.Steps()) == 0 || !named(p, only) {
			return v, nil
		}
		// A path that is not an attribute (a list element, a block) has no default.
		a, lookupErr := state.Schema.AttributeAtTerraformPath(ctx, p)
		if lookupErr == nil {
			if def, ok := defaultOf(a); ok {
				return defaultTerraformValue(ctx, p, v, def)
			}
		}
		return v, nil
	})
	if err != nil {
		diags.AddError("Completing the state with schema defaults failed", err.Error())
		return diags
	}
	state.Raw = filled
	return diags
}

// named reports whether the top-level attribute a path starts with is one of names.
func named(p *tftypes.AttributePath, names []string) bool {
	first, ok := p.Steps()[0].(tftypes.AttributeName)
	if !ok {
		return false
	}
	for _, n := range names {
		if n == string(first) {
			return true
		}
	}
	return false
}

// defaultTerraformValue is the default of the attribute at p, as a value of the type v has.
func defaultTerraformValue(ctx context.Context, p *tftypes.AttributePath, v tftypes.Value, def any) (tftypes.Value, error) {
	dv, err := defaultValue(ctx, def)
	if err != nil {
		return v, fmt.Errorf("%s: %w", p, err)
	}
	tv, err := dv.ToTerraformValue(ctx)
	if err != nil {
		return v, fmt.Errorf("%s: converting the default: %w", p, err)
	}
	if !tv.Type().Equal(v.Type()) {
		return v, fmt.Errorf("%s: the default is a %s, the attribute a %s", p, tv.Type(), v.Type())
	}
	return tv, nil
}

// defaultOf returns the Default field of a schema attribute, if it has one that is set.
func defaultOf(a any) (any, bool) {
	v := reflect.ValueOf(a)
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil, false
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil, false
	}
	f := v.FieldByName("Default")
	if !f.IsValid() || f.IsNil() {
		return nil, false
	}
	return f.Interface(), true
}

// defaultValue runs a schema default as the framework does when it plans an unset attribute.
func defaultValue(ctx context.Context, def any) (attr.Value, error) {
	p := path.Empty()
	var diags diag.Diagnostics
	var out attr.Value
	switch d := def.(type) {
	case defaults.Bool:
		var r defaults.BoolResponse
		d.DefaultBool(ctx, defaults.BoolRequest{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	case defaults.String:
		var r defaults.StringResponse
		d.DefaultString(ctx, defaults.StringRequest{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	case defaults.Int64:
		var r defaults.Int64Response
		d.DefaultInt64(ctx, defaults.Int64Request{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	case defaults.Int32:
		var r defaults.Int32Response
		d.DefaultInt32(ctx, defaults.Int32Request{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	case defaults.Float64:
		var r defaults.Float64Response
		d.DefaultFloat64(ctx, defaults.Float64Request{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	case defaults.Number:
		var r defaults.NumberResponse
		d.DefaultNumber(ctx, defaults.NumberRequest{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	case defaults.List:
		var r defaults.ListResponse
		d.DefaultList(ctx, defaults.ListRequest{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	case defaults.Map:
		var r defaults.MapResponse
		d.DefaultMap(ctx, defaults.MapRequest{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	case defaults.Object:
		var r defaults.ObjectResponse
		d.DefaultObject(ctx, defaults.ObjectRequest{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	case defaults.Set:
		var r defaults.SetResponse
		d.DefaultSet(ctx, defaults.SetRequest{Path: p}, &r)
		out, diags = r.PlanValue, r.Diagnostics
	default:
		return nil, fmt.Errorf("a default of type %T is not supported", def)
	}
	if diags.HasError() {
		return nil, fmt.Errorf("evaluating the default: %v", diags)
	}
	return out, nil
}
