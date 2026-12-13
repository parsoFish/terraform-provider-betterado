//go:build all || data_elastic_pools || data_elastic_nodes || data_environments || data_hub_license || data_resource_usage

package taskagent

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

// taskagent23State decodes the state a successful Read produced.
func taskagent23State(t *testing.T, resp *datasource.ReadResponse, out any) {
	t.Helper()
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.State.Get(context.Background(), out).HasError())
}

// taskagent23StringValid runs the validators of a string attribute and reports whether value passes.
func taskagent23StringValid(t *testing.T, sch dsschema.Schema, attr, value string) bool {
	t.Helper()
	a, ok := sch.Attributes[attr].(dsschema.StringAttribute)
	require.True(t, ok, "%s is not a string attribute", attr)
	for _, v := range a.Validators {
		resp := validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attr), ConfigValue: types.StringValue(value)}, &resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

// taskagent23Int64Valid runs the validators of an int64 attribute and reports whether value passes.
func taskagent23Int64Valid(t *testing.T, sch dsschema.Schema, attr string, value int64) bool {
	t.Helper()
	a, ok := sch.Attributes[attr].(dsschema.Int64Attribute)
	require.True(t, ok, "%s is not an int64 attribute", attr)
	for _, v := range a.Validators {
		resp := validator.Int64Response{}
		v.ValidateInt64(context.Background(), validator.Int64Request{Path: path.Root(attr), ConfigValue: types.Int64Value(value)}, &resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}
