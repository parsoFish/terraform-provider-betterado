//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

func TestFrameworkProvider_RegistersDashboardWidgetResource(t *testing.T) {
	p, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	foundResource := false
	for _, factory := range p.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_dashboard_widget" {
			foundResource = true
		}
	}
	require.True(t, foundResource, "framework provider must register the betterado_dashboard_widget resource")
}
