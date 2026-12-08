//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seOpenshiftSensitiveBlockAttr returns one attribute of a nested block of the
// OpenShift resource schema.
func seOpenshiftSensitiveBlockAttr(t *testing.T, block, attr string) schema.Attribute {
	t.Helper()
	var resp resource.SchemaResponse
	NewServiceEndpointOpenshiftResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	b, ok := resp.Schema.Blocks[block].(schema.ListNestedBlock)
	require.True(t, ok, "block %s must be a list nested block", block)
	a, ok := b.NestedObject.Attributes[attr]
	require.True(t, ok, "block %s must have attribute %s", block, attr)
	return a
}

// Every credential of the OpenShift resource is sensitive, so Terraform never
// prints it in a plan, an apply or the state outputs.
func TestSeOpenshift_CredentialsAreSensitive(t *testing.T) {
	for _, tc := range []struct{ block, attr string }{
		{"auth_basic", "username"},
		{"auth_basic", "password"},
		{"auth_token", "token"},
		{"auth_none", "kube_config"},
	} {
		t.Run(tc.block+"."+tc.attr, func(t *testing.T) {
			assert.True(t, seOpenshiftSensitiveBlockAttr(t, tc.block, tc.attr).IsSensitive())
		})
	}
}

// The data source never exposes the token, the kubeconfig or the password: it
// has no such attribute, and anything it does return is not a credential.
func TestSeOpenshift_DataSourceExposesNoCredential(t *testing.T) {
	var resp datasource.SchemaResponse
	NewServiceEndpointOpenshiftDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	for _, name := range []string{"token", "kube_config", "password", "auth_token", "auth_none", "auth_basic"} {
		_, found := resp.Schema.Attributes[name]
		assert.False(t, found, "data source must not have attribute %s", name)
		_, found = resp.Schema.Blocks[name]
		assert.False(t, found, "data source must not have block %s", name)
	}
	authz, ok := resp.Schema.Attributes["authorization"].(dsschema.MapAttribute)
	require.True(t, ok)
	assert.False(t, authz.IsSensitive(), "authorization only carries the scheme name")
}
