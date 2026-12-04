//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_ExtensionInstallImportable asserts betterado_extension_install is registered and
// implements import.
func TestFrameworkProvider_ExtensionInstallImportable(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	found := false
	for _, factory := range withResources.Resources(context.Background()) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		if meta.TypeName != "betterado_extension_install" {
			continue
		}
		found = true
		_, canImport := r.(resource.ResourceWithImportState)
		require.True(t, canImport, "betterado_extension_install must implement ImportState")
	}
	require.True(t, found, "framework provider must register betterado_extension_install")
}
