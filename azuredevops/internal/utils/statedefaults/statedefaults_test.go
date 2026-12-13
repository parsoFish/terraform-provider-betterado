//go:build all || helper

package statedefaults

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func statedefaultsTestSchema() schema.Schema {
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":    schema.StringAttribute{Computed: true},
			"flag":  schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"label": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("x")},
			"plain": schema.StringAttribute{Optional: true},
			"nested": schema.SingleNestedAttribute{Optional: true, Attributes: map[string]schema.Attribute{
				"inner": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			}},
		},
		Blocks: map[string]schema.Block{
			"item": schema.ListNestedBlock{NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{
				"name":   schema.StringAttribute{Required: true},
				"strict": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			}}},
		},
	}
}

func statedefaultsTestState(t *testing.T, vals map[string]tftypes.Value) tfsdk.State {
	t.Helper()
	s := statedefaultsTestSchema()
	typ := s.Type().TerraformType(context.Background()).(tftypes.Object)
	all := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		all[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range vals {
		all[k] = v
	}
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(typ, all)}
}

func statedefaultsAttr(t *testing.T, st tfsdk.State, name string) tftypes.Value {
	t.Helper()
	var m map[string]tftypes.Value
	require.NoError(t, st.Raw.As(&m))
	return m[name]
}

// A null attribute with a default takes it; a null one without stays null.
func TestFillNull_replacesNullWithTheDefault(t *testing.T) {
	st := statedefaultsTestState(t, nil)
	require.False(t, FillNull(context.Background(), &st, "flag", "label", "nested", "item").HasError())

	var flag bool
	require.NoError(t, statedefaultsAttr(t, st, "flag").As(&flag))
	assert.True(t, flag)
	var label string
	require.NoError(t, statedefaultsAttr(t, st, "label").As(&label))
	assert.Equal(t, "x", label)
	assert.True(t, statedefaultsAttr(t, st, "plain").IsNull(), "no default: stays null")
	assert.True(t, statedefaultsAttr(t, st, "id").IsNull())
	assert.True(t, statedefaultsAttr(t, st, "nested").IsNull(), "a null object is not made up")
}

// What the service returned is never replaced, even when it differs from the default.
func TestFillNull_keepsAValueTheServiceReturned(t *testing.T) {
	st := statedefaultsTestState(t, map[string]tftypes.Value{
		"flag":  tftypes.NewValue(tftypes.Bool, false),
		"label": tftypes.NewValue(tftypes.String, "service"),
	})
	require.False(t, FillNull(context.Background(), &st, "flag", "label", "nested", "item").HasError())

	var flag bool
	require.NoError(t, statedefaultsAttr(t, st, "flag").As(&flag))
	assert.False(t, flag)
	var label string
	require.NoError(t, statedefaultsAttr(t, st, "label").As(&label))
	assert.Equal(t, "service", label)
}

// Attributes inside a nested attribute and inside the elements of a block are completed too.
func TestFillNull_reachesNestedAttributesAndBlockElements(t *testing.T) {
	s := statedefaultsTestSchema()
	typ := s.Type().TerraformType(context.Background()).(tftypes.Object)
	nestedType := typ.AttributeTypes["nested"].(tftypes.Object)
	itemType := typ.AttributeTypes["item"].(tftypes.List).ElementType.(tftypes.Object)
	st := statedefaultsTestState(t, map[string]tftypes.Value{
		"nested": tftypes.NewValue(nestedType, map[string]tftypes.Value{"inner": tftypes.NewValue(tftypes.Bool, nil)}),
		"item": tftypes.NewValue(typ.AttributeTypes["item"], []tftypes.Value{
			tftypes.NewValue(itemType, map[string]tftypes.Value{
				"name": tftypes.NewValue(tftypes.String, "a"), "strict": tftypes.NewValue(tftypes.Bool, nil),
			}),
			tftypes.NewValue(itemType, map[string]tftypes.Value{
				"name": tftypes.NewValue(tftypes.String, "b"), "strict": tftypes.NewValue(tftypes.Bool, false),
			}),
		}),
	})
	require.False(t, FillNull(context.Background(), &st, "flag", "label", "nested", "item").HasError())

	var nested map[string]tftypes.Value
	require.NoError(t, statedefaultsAttr(t, st, "nested").As(&nested))
	var inner bool
	require.NoError(t, nested["inner"].As(&inner))
	assert.False(t, inner)

	var items []tftypes.Value
	require.NoError(t, statedefaultsAttr(t, st, "item").As(&items))
	require.Len(t, items, 2)
	for i, want := range []bool{true, false} {
		var elem map[string]tftypes.Value
		require.NoError(t, items[i].As(&elem))
		var strict bool
		require.NoError(t, elem["strict"].As(&strict))
		assert.Equal(t, want, strict, "element %d", i)
	}
}

// A state that is gone stays gone.
func TestFillNull_leavesANullStateAlone(t *testing.T) {
	s := statedefaultsTestSchema()
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, FillNull(context.Background(), &st, "flag", "label", "nested", "item").HasError())
	assert.True(t, st.Raw.IsNull())
}

// Only the attributes named are completed: an attribute the service can return keeps its null.
func TestFillNull_leavesAnAttributeThatIsNotNamedNull(t *testing.T) {
	st := statedefaultsTestState(t, nil)
	require.False(t, FillNull(context.Background(), &st, "flag").HasError())

	assert.False(t, statedefaultsAttr(t, st, "flag").IsNull())
	assert.True(t, statedefaultsAttr(t, st, "label").IsNull(), "label has a default but was not named")

	untouched := statedefaultsTestState(t, nil)
	require.False(t, FillNull(context.Background(), &untouched).HasError())
	assert.True(t, statedefaultsAttr(t, untouched, "flag").IsNull(), "naming nothing completes nothing")
}
