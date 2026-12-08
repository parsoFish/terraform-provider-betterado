//go:build all || feed

package feed

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/stretchr/testify/require"
)

// feedAdoptionInitPrivate gives a request or response the private state the
// framework would hand a resource and returns it as a store. The framework's
// type is internal, so it is built by reflection.
func feedAdoptionInitPrivate(t *testing.T, target any) adoption.Store {
	t.Helper()
	field := reflect.ValueOf(target).Elem().FieldByName("Private")
	require.True(t, field.IsValid(), "%T has no Private field", target)
	if field.IsNil() {
		field.Set(reflect.New(field.Type().Elem()))
	}
	store, ok := field.Interface().(adoption.Store)
	require.True(t, ok, "%T Private is not a private store", target)
	return store
}

// feedAdoptionCreate runs Create for a planned model and returns the response
// with the store holding what Create recorded.
func feedAdoptionCreate(t *testing.T, r resource.Resource, plan any) (*resource.CreateResponse, adoption.Store) {
	t.Helper()
	resp := &resource.CreateResponse{State: feedWP05NullState(t, r)}
	store := feedAdoptionInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: feedWP05Plan(t, r, plan)}, resp)
	return resp, store
}

// feedAdoptionDelete runs Delete for a state. A non-nil record is stored as the
// value recorded at adoption; nil is an imported resource.
func feedAdoptionDelete(t *testing.T, r resource.Resource, state any, record any) *resource.DeleteResponse {
	t.Helper()
	resp := &resource.DeleteResponse{State: feedWP05State(t, r, state)}
	req := resource.DeleteRequest{State: feedWP05State(t, r, state)}
	store := feedAdoptionInitPrivate(t, &req)
	if record != nil {
		raw, err := json.Marshal(record)
		require.NoError(t, err)
		require.False(t, store.SetKey(context.Background(), feedAdoptionPriorKey, raw).HasError())
	}
	r.Delete(context.Background(), req, resp)
	return resp
}

// feedAdoptionRecorded reads back what Create recorded.
func feedAdoptionRecorded[T any](t *testing.T, store adoption.Store) (T, bool) {
	t.Helper()
	got, found, diags := adoption.Recorded[T](context.Background(), store, feedAdoptionPriorKey)
	require.False(t, diags.HasError(), "%v", diags)
	return got, found
}
