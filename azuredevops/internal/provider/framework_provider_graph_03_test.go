//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasUserResource asserts the betterado_user resource is
// registered and implements import.
func TestFrameworkProvider_HasUserResource(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	const typeName = "betterado_user"
	found := false
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName != typeName {
			continue
		}
		found = true
		_, canImport := r.(resource.ResourceWithImportState)
		require.True(t, canImport, "%s must implement ImportState", typeName)
	}
	require.True(t, found, "%s must be registered in Resources()", typeName)
}
