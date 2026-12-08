package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// endpointValues are the attribute values of one typed service endpoint
// resource or data source object, by attribute name. The types differ in their
// attributes, so the base never holds them in a typed struct; a type's
// specification reads and writes the ones it owns through the accessors.
type endpointValues map[string]attr.Value

// with returns a copy of v with name set to value; v is left as it is.
func (v endpointValues) with(name string, value attr.Value) endpointValues {
	out := make(endpointValues, len(v)+1)
	for k, x := range v {
		out[k] = x
	}
	out[name] = value
	return out
}

// str returns the string attribute name; a missing one is null.
func (v endpointValues) str(name string) types.String {
	s, ok := v[name].(types.String)
	if !ok {
		return types.StringNull()
	}
	return s
}

// boolean returns the bool attribute name; a missing one is null.
func (v endpointValues) boolean(name string) types.Bool {
	b, ok := v[name].(types.Bool)
	if !ok {
		return types.BoolNull()
	}
	return b
}

// int64 returns the int64 attribute name; a missing one is null.
func (v endpointValues) int64(name string) types.Int64 {
	n, ok := v[name].(types.Int64)
	if !ok {
		return types.Int64Null()
	}
	return n
}

// set returns the set attribute name as its elements; a missing or null one is empty.
func (v endpointValues) elements(name string) []attr.Value {
	switch c := v[name].(type) {
	case types.List:
		return c.Elements()
	case types.Set:
		return c.Elements()
	}
	return nil
}

// first returns the attributes of the first element of the list of objects
// name, and whether the list has one.
func (v endpointValues) first(name string) (endpointValues, bool) {
	elems := v.elements(name)
	if len(elems) == 0 {
		return nil, false
	}
	obj, ok := elems[0].(types.Object)
	if !ok {
		return nil, false
	}
	return endpointValues(obj.Attributes()), true
}

// objectGetter is what tfsdk.Plan, tfsdk.State and tfsdk.Config share.
type objectGetter interface {
	Get(ctx context.Context, target interface{}) diag.Diagnostics
}

// objectSetter is what tfsdk.State shares with the response types.
type objectSetter interface {
	Set(ctx context.Context, val interface{}) diag.Diagnostics
}

// loadEndpointValues reads every attribute of a plan, state or config.
func loadEndpointValues(ctx context.Context, g objectGetter) (endpointValues, diag.Diagnostics) {
	var obj types.Object
	diags := g.Get(ctx, &obj)
	if diags.HasError() {
		return nil, diags
	}
	return endpointValues(obj.Attributes()), diags
}

// storeEndpointValues writes values as the whole object of a state.
func storeEndpointValues(ctx context.Context, s objectSetter, attrTypes map[string]attr.Type, values endpointValues) diag.Diagnostics {
	obj, diags := types.ObjectValue(attrTypes, values)
	if diags.HasError() {
		return diags
	}
	diags.Append(s.Set(ctx, obj)...)
	return diags
}

// list returns the list attribute name; a missing one is null.
func (v endpointValues) list(name string) types.List {
	l, ok := v[name].(types.List)
	if !ok {
		return types.ListNull(types.StringType)
	}
	return l
}
