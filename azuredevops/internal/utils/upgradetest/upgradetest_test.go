//go:build all || helper

package upgradetest

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// upgradetestResource is a resource whose Read returns the state as it is, with one flag that has
// a default and one stable computed value.
type upgradetestResource struct{ replaceOnName bool }

func (upgradetestResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_upgradetest"
}

func (r upgradetestResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	var nameMods []planmodifier.String
	if r.replaceOnName {
		nameMods = []planmodifier.String{stringplanmodifier.RequiresReplace()}
	}
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name": schema.StringAttribute{Required: true, PlanModifiers: nameMods},
			"flag": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
		},
		Blocks: map[string]schema.Block{
			"item": schema.SetNestedBlock{NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{
				"key":   schema.StringAttribute{Required: true},
				"extra": schema.StringAttribute{Optional: true},
			}}},
		},
	}
}

func (upgradetestResource) Read(_ context.Context, _ resource.ReadRequest, _ *resource.ReadResponse) {
}

func (upgradetestResource) Create(_ context.Context, _ resource.CreateRequest, _ *resource.CreateResponse) {
}

func (upgradetestResource) Update(_ context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.State.Raw = req.Plan.Raw
}

func (upgradetestResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func upgradetestCase(state map[string]any) Case {
	return Case{
		NewResource: func() resource.Resource { return upgradetestResource{} },
		Client:      &client.AggregatedClient{},
		State:       state,
		Config:      map[string]any{"name": "a"},
	}
}

// A state that lacks an attribute with a default plans an update; the helper reports it.
func TestRun_reportsAnAttributeWhoseDefaultTheStateLacks(t *testing.T) {
	r := Run(t, upgradetestCase(map[string]any{"id": "1", "name": "a"}))
	assert.Equal(t, []string{"flag"}, r.Diffs)
	assert.False(t, r.Empty())
}

// A state that holds the default plans nothing.
func TestRun_emptyPlanWhenTheStateHoldsTheDefault(t *testing.T) {
	r := AssertEmptyPlan(t, upgradetestCase(map[string]any{"id": "1", "name": "a", "flag": false}))
	flag, set := r.RefreshedBool(t, "flag")
	assert.True(t, set)
	assert.False(t, flag)
	id, set := r.RefreshedString(t, "id")
	assert.True(t, set)
	assert.Equal(t, "1", id)
}

// A replacement counts only when the final planned value differs from the prior one.
func TestRun_reportsAReplacementOfAChangedValue(t *testing.T) {
	c := upgradetestCase(map[string]any{"id": "1", "name": "b", "flag": false})
	c.NewResource = func() resource.Resource { return upgradetestResource{replaceOnName: true} }
	r := Run(t, c)
	assert.Equal(t, []string{"name"}, r.RequiresReplace)
}

// Set blocks are paired with the prior element that has the same configured values.
func TestRun_pairsSetBlockElements(t *testing.T) {
	c := upgradetestCase(map[string]any{
		"id": "1", "name": "a", "flag": false,
		"item": []any{map[string]any{"key": "k"}},
	})
	c.Config["item"] = []any{map[string]any{"key": "k"}}
	AssertEmptyPlan(t, c)
}

// An unknown attribute name is a mistake in the test, not a null.
func TestToValue_rejectsWhatDoesNotFitTheType(t *testing.T) {
	obj := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"a": tftypes.String, "n": tftypes.Number, "l": tftypes.List{ElementType: tftypes.Bool}}}
	_, err := toValue(obj, map[string]any{"missing": "x"})
	require.Error(t, err)
	_, err = toValue(obj, map[string]any{"a": 1})
	require.Error(t, err)

	v, err := toValue(obj, map[string]any{"n": 3, "l": []any{true, false}})
	require.NoError(t, err)
	m := map[string]tftypes.Value{}
	require.NoError(t, v.As(&m))
	assert.True(t, m["a"].IsNull())
	var l []tftypes.Value
	require.NoError(t, m["l"].As(&l))
	assert.Len(t, l, 2)

	u, err := toValue(tftypes.String, Unknown)
	require.NoError(t, err)
	assert.False(t, u.IsKnown())
}
