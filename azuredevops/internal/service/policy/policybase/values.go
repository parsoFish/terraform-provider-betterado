package policybase

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Values are the attribute values of one resource or data source object, by
// attribute name. A policy type's attributes differ, so the base never holds
// them in a typed struct.
type Values map[string]attr.Value

// With returns a copy of v with name set to value; v is left as it is.
func (v Values) With(name string, value attr.Value) Values {
	out := make(Values, len(v)+1)
	for k, x := range v {
		out[k] = x
	}
	out[name] = value
	return out
}

// String returns the string attribute name; a missing one is null.
func (v Values) String(name string) types.String {
	s, _ := v[name].(types.String)
	return s
}

// Bool returns the bool attribute name; a missing one is null.
func (v Values) Bool(name string) types.Bool {
	b, _ := v[name].(types.Bool)
	return b
}

// List returns the list attribute name; a missing one is null.
func (v Values) List(name string) types.List {
	l, _ := v[name].(types.List)
	return l
}

// objectGetter is what tfsdk.Plan, tfsdk.State and tfsdk.Config share.
type objectGetter interface {
	Get(ctx context.Context, target interface{}) diag.Diagnostics
}

// objectSetter is what tfsdk.State shares with the response types.
type objectSetter interface {
	Set(ctx context.Context, val interface{}) diag.Diagnostics
}

// load reads every attribute of a plan, state or config.
func load(ctx context.Context, g objectGetter) (Values, diag.Diagnostics) {
	var obj types.Object
	diags := g.Get(ctx, &obj)
	if diags.HasError() {
		return nil, diags
	}
	return Values(obj.Attributes()), diags
}

// store writes values as the whole object of a state.
func store(ctx context.Context, s objectSetter, attrTypes map[string]attr.Type, values Values) diag.Diagnostics {
	obj, diags := types.ObjectValue(attrTypes, values)
	if diags.HasError() {
		return diags
	}
	diags.Append(s.Set(ctx, obj)...)
	return diags
}

// Int64 returns the int64 attribute name; a missing one is null.
func (v Values) Int64(name string) types.Int64 {
	n, _ := v[name].(types.Int64)
	return n
}
