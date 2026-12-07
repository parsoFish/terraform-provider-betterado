package build

import (
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// build04Time formats an API time as RFC 3339 in UTC. A missing time, and the zero time the
// service sends for "never" (0001-01-01), are null.
func build04Time(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

func build04UUID(id *uuid.UUID) types.String {
	if id == nil {
		return types.StringNull()
	}
	return types.StringValue(id.String())
}

func build04Int64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// build04StringOf returns the value of a named string type, null when it is not set.
func build04StringOf[T ~string](v *T) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*v))
}

// build04LinkHref reads the href of one relation of a `_links` value, which the SDK keeps untyped.
// A missing relation, or one that is not a link, is null.
func build04LinkHref(links interface{}, relation string) types.String {
	linkMap, ok := links.(map[string]interface{})
	if !ok {
		return types.StringNull()
	}
	link, ok := linkMap[relation].(map[string]interface{})
	if !ok {
		return types.StringNull()
	}
	href, ok := link["href"].(string)
	if !ok || href == "" {
		return types.StringNull()
	}
	return types.StringValue(href)
}
