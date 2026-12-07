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

// TestFrameworkProvider_HasScopeOnlyBranchPolicies asserts that each
// scope-only branch policy is registered as a resource and as a data source
// under one type name.
func TestFrameworkProvider_HasScopeOnlyBranchPolicies(t *testing.T) {
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")
	withDataSources, ok := prov.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	for _, typeName := range []string{
		"betterado_branch_policy_copilot_code_review",
		"betterado_branch_policy_proof_of_presence",
	} {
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
}
