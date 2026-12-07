//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasRelease10DataSources asserts the release runtime data sources are registered.
func TestFrameworkProvider_HasRelease10DataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		registered[resp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_release_history",
		"betterado_release_issues",
		"betterado_release_manual_intervention",
		"betterado_release_manual_interventions",
		"betterado_release_tags",
		"betterado_release_task_attachments",
	} {
		require.True(t, registered[name], "%s must be registered in DataSources()", name)
	}
}
