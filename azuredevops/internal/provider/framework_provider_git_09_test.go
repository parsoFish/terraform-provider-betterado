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

// TestFrameworkProvider_HasGit09Resources asserts that the resource of the git-09 package is registered.
func TestFrameworkProvider_HasGit09Resources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	registered := map[string]bool{}
	for _, factory := range prov.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName] = true
	}
	require.True(t, registered["betterado_git_pull_request_iteration_status"], "betterado_git_pull_request_iteration_status must be registered")
}

// TestFrameworkProvider_HasGit09DataSources asserts that the data sources of the git-09 package are registered.
func TestFrameworkProvider_HasGit09DataSources(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range prov.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_git_commits",
		"betterado_git_deleted_repositories",
		"betterado_git_merge_bases",
		"betterado_git_pull_request_iterations",
		"betterado_git_pull_request_reviewers",
	} {
		require.True(t, registered[name], "%s must be registered", name)
	}
}
