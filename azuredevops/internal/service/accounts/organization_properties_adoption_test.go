//go:build all || resource_organization_properties

package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

// organizationPropertiesInitPrivate gives a request or response the private
// state the framework would hand a resource (its type is internal, so it is
// built by reflection) and returns it as a store.
func organizationPropertiesInitPrivate(t *testing.T, target any) adoption.Store {
	t.Helper()
	field := reflect.ValueOf(target).Elem().FieldByName("Private")
	require.True(t, field.IsValid(), "%T has no Private field", target)
	if field.IsNil() {
		field.Set(reflect.New(field.Type().Elem()))
	}
	store, ok := field.Interface().(adoption.Store)
	require.True(t, ok)
	return store
}

func organizationPropertiesAdoptionStr(v string) *string { return &v }

func organizationPropertiesAdoptionRecorded(t *testing.T, store adoption.Store) (adoption.Bag, bool) {
	t.Helper()
	got, found, diags := adoption.Recorded[adoption.Bag](context.Background(), store, organizationPropertiesPriorKey)
	require.False(t, diags.HasError(), "%v", diags)
	return got, found
}

// organizationPropertiesAdoptionDelete runs Delete; a non-nil record is the bag
// recorded at adoption, nil is an imported resource.
func organizationPropertiesAdoptionDelete(t *testing.T, r *organizationPropertiesResource, props map[string]string, record adoption.Bag) *resource.DeleteResponse {
	t.Helper()
	s := organizationPropertiesTestSchema(t, r)
	prior := organizationPropertiesTestModel(organizationPropertiesTestOrgID, props)
	req := resource.DeleteRequest{State: organizationPropertiesTestState(t, s, &prior)}
	store := organizationPropertiesInitPrivate(t, &req)
	if record != nil {
		raw, err := json.Marshal(record)
		require.NoError(t, err)
		require.False(t, store.SetKey(context.Background(), organizationPropertiesPriorKey, raw).HasError())
	}
	resp := &resource.DeleteResponse{State: organizationPropertiesTestState(t, s, &prior)}
	r.Delete(context.Background(), req, resp)
	return resp
}

func TestOrganizationProperties_Create_RecordsWhatTheOrganizationHeldForTheManagedNames(t *testing.T) {
	// "a" exists with the very value the configuration sets; "b" does not.
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "1", "unmanaged": "keep"})
	r := organizationPropertiesTestResource(fake)

	resp, _ := organizationPropertiesCreate(t, r, map[string]string{"a": "1", "b": "2"})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	bag, found := organizationPropertiesAdoptionRecorded(t, resp.Private)
	require.True(t, found)
	require.NotNil(t, bag["a"], "a name present with the planned value is still recorded as existing")
	assert.Equal(t, "1", *bag["a"])
	assert.Contains(t, bag, "b")
	assert.Nil(t, bag["b"])
	assert.NotContains(t, bag, "unmanaged")
}

func TestOrganizationProperties_Create_KeepsStateAndRecordWhenTheRecordNeverShowsTheWrite(t *testing.T) {
	fake := newOrganizationPropertiesFake(nil)
	fake.staleReads = 1 << 30
	r := organizationPropertiesTestResource(fake)
	r.waiter = organizationPropertiesWaiter{timeout: 30 * time.Millisecond, interval: time.Millisecond}

	resp, _ := organizationPropertiesCreate(t, r, map[string]string{"k": "v"})

	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	_, found := organizationPropertiesAdoptionRecorded(t, resp.Private)
	assert.True(t, found, "the record survives the error")
}

func TestOrganizationProperties_Create_ARefusedWriteTracksNothing(t *testing.T) {
	fake := newOrganizationPropertiesFake(nil)
	fake.patchErr = errors.New("permission denied")
	r := organizationPropertiesTestResource(fake)

	resp, _ := organizationPropertiesCreate(t, r, map[string]string{"k": "v"})

	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestOrganizationProperties_Delete_RestoresWhatExistedRemovesWhatDidNotAndReadsBack(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "changed", "b": "2", "unmanaged": "u"})
	fake.staleReads = 2
	r := organizationPropertiesTestResource(fake)

	resp := organizationPropertiesAdoptionDelete(t, r, map[string]string{"a": "changed", "b": "2"},
		adoption.Bag{"a": organizationPropertiesAdoptionStr("orig"), "b": nil})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []organization.PropertyPatchOperation{
		{Op: "add", Path: "/a", Value: "orig"},
		{Op: "remove", Path: "/b"},
	}, fake.patches[0])
	assert.Equal(t, map[string]interface{}{"A": "orig", "Unmanaged": "u"}, fake.props[organization.ScopeOrganization])
}

func TestOrganizationProperties_Delete_ReturnsTheAPIMessageWhenTheRestoreIsRefused(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "changed"})
	fake.patchErr = errors.New("VS403: not allowed")
	r := organizationPropertiesTestResource(fake)

	resp := organizationPropertiesAdoptionDelete(t, r, map[string]string{"a": "changed"}, adoption.Bag{"a": organizationPropertiesAdoptionStr("orig")})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "VS403: not allowed")
}

func TestOrganizationProperties_Delete_AValueTheRecordDoesNotShowIsAnErrorNamingIt(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "changed"})
	fake.staleReads = 1 << 30
	r := organizationPropertiesTestResource(fake)
	r.waiter = organizationPropertiesWaiter{timeout: 30 * time.Millisecond, interval: time.Millisecond}

	resp := organizationPropertiesAdoptionDelete(t, r, map[string]string{"a": "changed"}, adoption.Bag{"a": organizationPropertiesAdoptionStr("orig")})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not be put back")
}

func TestOrganizationProperties_Delete_NeverRemovesANameThatIsAlreadyGone(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "orig"})
	r := organizationPropertiesTestResource(fake)

	resp := organizationPropertiesAdoptionDelete(t, r, map[string]string{"a": "orig", "gone": "x"},
		adoption.Bag{"a": organizationPropertiesAdoptionStr("orig"), "gone": nil})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.patches, 1)
	assert.Equal(t, []organization.PropertyPatchOperation{{Op: "add", Path: "/a", Value: "orig"}}, fake.patches[0], "removing a name that is not there is an error on some routes")
}

func TestOrganizationProperties_Delete_ImportedResourceLeavesTheProperties(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "1"})
	r := organizationPropertiesTestResource(fake)

	resp := organizationPropertiesAdoptionDelete(t, r, map[string]string{"a": "1"}, nil)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, fake.patches)
}

func TestOrganizationProperties_Update_RecordsNamesTheConfigurationAdds(t *testing.T) {
	fake := newOrganizationPropertiesFake(map[string]interface{}{"a": "1", "n": "theirs"})
	r := organizationPropertiesTestResource(fake)
	s := organizationPropertiesTestSchema(t, r)
	prior := organizationPropertiesTestModel(organizationPropertiesTestOrgID, map[string]string{"a": "1"})
	plan := organizationPropertiesTestModel(organizationPropertiesTestOrgID, map[string]string{"a": "1", "n": "mine"})

	resp := &resource.UpdateResponse{State: organizationPropertiesTestState(t, s, &prior)}
	store := organizationPropertiesInitPrivate(t, resp)
	raw, err := json.Marshal(adoption.Bag{"a": organizationPropertiesAdoptionStr("1")})
	require.NoError(t, err)
	require.False(t, store.SetKey(context.Background(), organizationPropertiesPriorKey, raw).HasError())
	r.Update(context.Background(), resource.UpdateRequest{Plan: organizationPropertiesTestPlan(t, s, plan), State: organizationPropertiesTestState(t, s, &prior)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	bag, found := organizationPropertiesAdoptionRecorded(t, store)
	require.True(t, found)
	require.NotNil(t, bag["n"])
	assert.Equal(t, "theirs", *bag["n"], "the value the organization held before the update wrote it")
}

// The names a restore removes are the ones the record shows: a replica that does not show a name
// yet must not decide that there is nothing to remove.
func TestOrganizationProperties_Delete_RemovesANameAStaleReadDidNotShow(t *testing.T) {
	fake := newOrganizationPropertiesFake(nil)
	require.NoError(t, fake.UpdateProperties(context.Background(), "contoso", organization.ScopeOrganization, organizationPropertiesTestOrgID,
		[]organization.PropertyPatchOperation{{Op: "add", Path: "/b", Value: "2"}}))
	fake.patches = nil
	fake.script = []bool{false, true, true}
	r := organizationPropertiesTestResource(fake)

	resp := organizationPropertiesAdoptionDelete(t, r, map[string]string{"b": "2"}, adoption.Bag{"b": nil})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.patches, 1)
	assert.Equal(t, []organization.PropertyPatchOperation{{Op: "remove", Path: "/b"}}, fake.patches[0])
	assert.Empty(t, fake.props[organization.ScopeOrganization])
}
