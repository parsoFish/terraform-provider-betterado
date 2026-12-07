//go:build all || graph

package graph

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

// TestDescriptorDataSource_StorageKeyValidator holds the graph-047 parity: a
// storage key that is not a UUID is rejected at plan, as the API rejects it.
func TestDescriptorDataSource_StorageKeyValidator(t *testing.T) {
	var resp datasource.SchemaResponse
	NewDescriptorDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())

	attr, ok := resp.Schema.Attributes["storage_key"]
	require.True(t, ok)
	strAttr, ok := attr.(interface {
		StringValidators() []validator.String
	})
	require.True(t, ok, "storage_key must be a string attribute")
	validators := strAttr.StringValidators()
	require.NotEmpty(t, validators, "storage_key must carry a UUID validator")

	cases := map[string]bool{
		"6b2c0a4e-1f3d-4c5a-9e8b-7d6f5a4b3c2d": true,
		"not-a-uuid":                           false,
		"":                                     false,
		"6b2c0a4e1f3d4c5a9e8b7d6f5a4b3c2dzz":   false,
	}
	for value, valid := range cases {
		hasErr := false
		for _, v := range validators {
			r := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, r)
			hasErr = hasErr || r.Diagnostics.HasError()
		}
		require.Equal(t, !valid, hasErr, "storage_key %q", value)
	}
}
