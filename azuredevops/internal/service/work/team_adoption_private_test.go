//go:build all || work

package work

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// teamAdoptionTestPrivate gives target (a pointer to a resource request or response)
// an empty Private. The type of that field lives in the framework's internal package,
// so a test cannot build one by name; this builds it by reflection.
func teamAdoptionTestPrivate(t *testing.T, target any) {
	t.Helper()
	field := reflect.ValueOf(target).Elem().FieldByName("Private")
	require.True(t, field.IsValid(), "%T has no Private field", target)
	if field.IsNil() {
		field.Set(reflect.New(field.Type().Elem()))
	}
}

// teamAdoptionTestSharePrivate hands the private state of one response to the next
// request, as Terraform does between a create and a destroy.
func teamAdoptionTestSharePrivate(t *testing.T, from, to any) {
	t.Helper()
	src := reflect.ValueOf(from).Elem().FieldByName("Private")
	dst := reflect.ValueOf(to).Elem().FieldByName("Private")
	require.True(t, src.IsValid() && dst.IsValid())
	dst.Set(src)
}
