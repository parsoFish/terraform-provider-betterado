//go:build all || notification

package notification

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// notification07StatusError builds the error the SDK returns for an HTTP status.
func notification07StatusError(status int) error {
	code := status
	return azuredevops.WrappedError{StatusCode: &code}
}

// notification07Ctx is the context every notification-07 test uses.
func notification07Ctx() context.Context { return context.Background() }

// notification07Object builds an object value of the given type; attributes the
// map omits are null.
func notification07Object(t *testing.T, objType tftypes.Type, values map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	obj, ok := objType.(tftypes.Object)
	require.True(t, ok, "schema type must be an object")
	full := map[string]tftypes.Value{}
	for name, attrType := range obj.AttributeTypes {
		if v, set := values[name]; set {
			full[name] = v
			continue
		}
		full[name] = tftypes.NewValue(attrType, nil)
	}
	return tftypes.NewValue(objType, full)
}

// notification07NotFound is the 404 the service answers for a missing object.
func notification07NotFound() error { return notification07StatusError(http.StatusNotFound) }

// notification07Boom is a non-404 service error.
func notification07Boom() error { return notification07StatusError(http.StatusInternalServerError) }
