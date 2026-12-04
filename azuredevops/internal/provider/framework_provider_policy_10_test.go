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

// TestFrameworkProvider_HasRepositoryPolicyAuthorEmailPatternDataSource asserts the
// resource and its typed data source are both registered under one type name.
func TestFrameworkProvider_HasRepositoryPolicyAuthorEmailPatternDataSource(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	const typeName = "betterado_repository_policy_author_email_pattern"

	foundResource := false
	for _, factory := range withResources.Resources(context.Background()) {
		var meta resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		foundResource = foundResource || meta.TypeName == typeName
	}
	require.True(t, foundResource, "%s must be registered in Resources()", typeName)

	foundDataSource := false
	for _, factory := range withDataSources.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		foundDataSource = foundDataSource || meta.TypeName == typeName
	}
	require.True(t, foundDataSource, "%s must be registered in DataSources()", typeName)
}
