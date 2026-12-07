//go:build all || collection

package collection

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

func collectionPropertiesTestResource(f *collectionFake) *collectionPropertiesResource {
	return &collectionPropertiesResource{collections: f, settle: collectionTestSettle()}
}

func collectionPropertiesTestMap(t *testing.T, props map[string]string) types.Map {
	t.Helper()
	m, diags := types.MapValueFrom(context.Background(), types.StringType, props)
	require.False(t, diags.HasError())
	return m
}

func collectionPropertiesTestPlan(t *testing.T, props map[string]string) collectionPropertiesModel {
	return collectionPropertiesModel{ID: types.StringUnknown(), CollectionID: types.StringUnknown(), Properties: collectionPropertiesTestMap(t, props)}
}

func collectionPropertiesTestState(t *testing.T, props map[string]string) collectionPropertiesModel {
	return collectionPropertiesModel{ID: types.StringValue(collectionTestID), CollectionID: types.StringValue(collectionTestID), Properties: collectionPropertiesTestMap(t, props)}
}

func collectionPropertiesTestGot(t *testing.T, m collectionPropertiesModel) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.False(t, m.Properties.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func TestCollectionPropertiesDiff(t *testing.T) {
	ops := collectionPropertiesDiff(
		map[string]string{"keep": "1", "change": "1", "drop": "1"},
		map[string]string{"keep": "1", "change": "2", "new": "3"},
	)
	require.Equal(t, []orgcollection.PropertyPatchOperation{
		{Op: "add", Path: "/change", Value: "2"},
		{Op: "add", Path: "/new", Value: "3"},
		{Op: "remove", Path: "/drop"},
	}, ops)
	require.Empty(t, collectionPropertiesDiff(map[string]string{"a": "1"}, map[string]string{"a": "1"}))
}

func TestCollectionPropertyPointerEscapes(t *testing.T) {
	require.Equal(t, "/a~1b~0c", collectionPropertyPointer("a/b~c"))
}

func TestCollectionPropertyString(t *testing.T) {
	require.Equal(t, "plain", collectionPropertyString("plain"))
	require.Equal(t, "typed", collectionPropertyString(map[string]interface{}{"$type": "System.String", "$value": "typed"}))
	require.Equal(t, "42", collectionPropertyString(float64(42)))
	require.Equal(t, "true", collectionPropertyString(true))
}

func TestCollectionPropertiesCreateWaitsOutStaleReads(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 3
	r := collectionPropertiesTestResource(f)
	resp, got := collectionTestCreate(t, resource.Resource(r), collectionPropertiesTestPlan(t, map[string]string{"a": "1", "b": "2"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, map[string]string{"a": "1", "b": "2"}, collectionPropertiesTestGot(t, got))
	require.Equal(t, collectionTestID, got.ID.ValueString())
	require.Len(t, f.patches, 1)
}

func TestCollectionPropertiesCreateTimesOutWhenBagNeverShowsTheWrite(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 1 << 20
	r := collectionPropertiesTestResource(f)
	r.settle.timeout = 30 * time.Millisecond
	resp, _ := collectionTestCreate(t, resource.Resource(r), collectionPropertiesTestPlan(t, map[string]string{"a": "1"}))
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func TestCollectionPropertiesCreateSurfacesPatchError(t *testing.T) {
	f := newCollectionFake()
	f.patchErr = collectionTestStatusError(400)
	resp, _ := collectionTestCreate(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestPlan(t, map[string]string{"a": "1"}))
	require.True(t, resp.Diagnostics.HasError())
}

func TestCollectionPropertiesReadTracksOnlyManagedKeys(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"A": "1", "unmanaged": "x"}
	resp, got := collectionTestRead(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": "0", "b": "2"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, map[string]string{"a": "1"}, collectionPropertiesTestGot(t, got), "drifted value read, missing key dropped, unmanaged key ignored")
}

func TestCollectionPropertiesReadWaitsOutAReplicaThatLacksTheKey(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 3
	f.queue(func() { f.record.Properties["A"] = "1" })
	resp, got := collectionTestRead(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": "1"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.State.Raw.IsNull(), "a key missing from one stale read does not remove the resource")
	require.Equal(t, map[string]string{"a": "1"}, collectionPropertiesTestGot(t, got))
}

func TestCollectionPropertiesReadWaitsOutAReplicaThatServesAnEmptyBagAfterAWrite(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 400 // many consecutive reads of a bag without the keys
	f.queue(func() {
		f.record.Properties["A"] = "1"
		f.record.Properties["B"] = "2"
	})
	resp, got := collectionTestRead(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": "1", "b": "2"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.State.Raw.IsNull(), "a replica that still serves an empty bag does not remove a resource the write already confirmed")
	require.Equal(t, map[string]string{"a": "1", "b": "2"}, collectionPropertiesTestGot(t, got))
}

func TestCollectionPropertiesReadWaitsOutAReplicaThatServesTheOldValue(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"A": "old"}
	f.staleReads = 5
	f.queue(func() { f.record.Properties["A"] = "new" })
	resp, got := collectionTestRead(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": "new"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, map[string]string{"a": "new"}, collectionPropertiesTestGot(t, got), "the refresh waits for the written value rather than reporting the old one as drift")
}

func TestCollectionPropertiesReadReportsValueDriftThatDoesNotClear(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"A": "changed elsewhere"}
	resp, got := collectionTestRead(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": "1"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, map[string]string{"a": "changed elsewhere"}, collectionPropertiesTestGot(t, got), "a value that stays different is drift")
}

func TestCollectionPropertiesReadAfterImportAcceptsAnyPresentValue(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"A": "served"}
	f.staleReads = 1
	f.queue(func() {})
	resp, got := collectionTestRead(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": ""}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, map[string]string{"a": "served"}, collectionPropertiesTestGot(t, got), "the import placeholder is replaced by the served value without waiting for a match")
}

func TestCollectionPropertiesReadRemovesWhenEveryKeyIsGone(t *testing.T) {
	f := newCollectionFake()
	resp, _ := collectionTestRead(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": "1"}))
	require.False(t, resp.Diagnostics.HasError())
	require.True(t, resp.State.Raw.IsNull())
}

func TestCollectionPropertiesReadMatchesKeysCaseInsensitivelyAndKeepsTheirSpelling(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"Mixed-case": map[string]interface{}{"$type": "System.String", "$value": "2"}}
	resp, got := collectionTestRead(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"mixed-case": "2"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, map[string]string{"mixed-case": "2"}, collectionPropertiesTestGot(t, got), "the configured spelling is kept")
}

func TestCollectionPropertiesCreateSettlesAgainstServiceNormalisedKeys(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 1
	resp, got := collectionTestCreate(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestPlan(t, map[string]string{"lower-key": "v"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, map[string]string{"lower-key": "v"}, collectionPropertiesTestGot(t, got))
	require.Contains(t, f.record.Properties, "Lower-key", "the fake stores it upper-cased, as the service does")
}

func TestCollectionPropertiesNeverTouchesUnmanagedPolicyKeys(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"Policy.Example": map[string]interface{}{"$type": "System.Boolean", "$value": true}}
	r := collectionPropertiesTestResource(f)
	resp, got := collectionTestCreate(t, resource.Resource(r), collectionPropertiesTestPlan(t, map[string]string{"mine": "1"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, map[string]string{"mine": "1"}, collectionPropertiesTestGot(t, got))
	require.False(t, collectionTestDelete(t, resource.Resource(r), got).Diagnostics.HasError())
	require.Contains(t, f.record.Properties, "Policy.Example")
	require.NotContains(t, f.record.Properties, "Mine")
}

func TestCollectionPropertiesParseImportID(t *testing.T) {
	id, keys, err := collectionPropertiesParseImportID("abc/one, two ,three")
	require.NoError(t, err)
	require.Equal(t, "abc", id)
	require.Equal(t, []string{"one", "two", "three"}, keys)
	for _, bad := range []string{"", "abc", "abc/", "/one", "abc/ , "} {
		_, _, err := collectionPropertiesParseImportID(bad)
		require.Error(t, err, "id %q", bad)
	}
}

func TestCollectionPropertiesImportStateSetsTheNamedKeys(t *testing.T) {
	r := collectionPropertiesTestResource(newCollectionFake())
	resp := &resource.ImportStateResponse{State: collectionTestEmptyState(t, collectionTestSchema(t, r))}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: collectionTestID + "/a,b"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got collectionPropertiesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	require.Equal(t, collectionTestID, got.ID.ValueString())
	require.Equal(t, map[string]string{"a": "", "b": ""}, collectionPropertiesTestGot(t, got))
}

func TestCollectionPropertiesReadRefusesAnotherCollection(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"a": "1"}
	state := collectionPropertiesTestState(t, map[string]string{"a": "1"})
	state.ID = types.StringValue("22222222-2222-2222-2222-222222222222")
	resp, _ := collectionTestRead(t, resource.Resource(collectionPropertiesTestResource(f)), state)
	require.True(t, resp.Diagnostics.HasError())
}

func TestCollectionPropertiesUpdateAddsChangesAndRemoves(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"keep": "1", "change": "1", "drop": "1"}
	f.staleReads = 2
	state := collectionPropertiesTestState(t, map[string]string{"keep": "1", "change": "1", "drop": "1"})
	plan := collectionPropertiesTestPlan(t, map[string]string{"keep": "1", "change": "2", "new": "3"})
	plan.ID, plan.CollectionID = state.ID, state.CollectionID
	resp, got := collectionTestUpdate(t, resource.Resource(collectionPropertiesTestResource(f)), state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, map[string]string{"keep": "1", "change": "2", "new": "3"}, collectionPropertiesTestGot(t, got))
	require.NotContains(t, f.record.Properties, "drop")
}

func TestCollectionPropertiesDeleteRemovesOnlyManagedKeys(t *testing.T) {
	f := newCollectionFake()
	f.record.Properties = map[string]interface{}{"A": "1", "unmanaged": "x"}
	f.staleReads = 2
	resp := collectionTestDelete(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": "1", "already-gone": "2"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.patches, 1)
	require.Equal(t, []orgcollection.PropertyPatchOperation{{Op: "remove", Path: "/a"}, {Op: "remove", Path: "/already-gone"}}, f.patches[0])
	require.Contains(t, f.record.Properties, "unmanaged")
	require.NotContains(t, f.record.Properties, "A")
}

func TestCollectionPropertiesDeleteRemovesWithoutReadingFirst(t *testing.T) {
	f := newCollectionFake()
	f.staleReads = 1 << 20 // a lagging replica that shows nothing
	f.record.Properties = map[string]interface{}{}
	r := collectionPropertiesTestResource(f)
	resp := collectionTestDelete(t, resource.Resource(r), collectionPropertiesTestState(t, map[string]string{"a": "1"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.patches, 1, "the removal is sent even though no read shows the key")
}

func TestCollectionPropertiesDeleteSurfacesPatchError(t *testing.T) {
	f := newCollectionFake()
	f.patchErr = collectionTestStatusError(403)
	resp := collectionTestDelete(t, resource.Resource(collectionPropertiesTestResource(f)), collectionPropertiesTestState(t, map[string]string{"a": "1"}))
	require.True(t, resp.Diagnostics.HasError())
}

func TestCollectionPropertiesImportRequiresID(t *testing.T) {
	r := collectionPropertiesTestResource(newCollectionFake())
	resp := &resource.ImportStateResponse{State: collectionTestEmptyState(t, collectionTestSchema(t, r))}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: ""}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
