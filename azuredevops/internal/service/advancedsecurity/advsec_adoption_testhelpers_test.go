//go:build all || advancedsecurity

package advancedsecurity

import (
	"reflect"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/stretchr/testify/require"
)

// advsecInitPrivate gives a request or response the private state the framework
// would hand a resource and returns it as a store. The framework's type is
// internal, so it is built by reflection.
func advsecInitPrivate(t *testing.T, target any) adoption.Store {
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
