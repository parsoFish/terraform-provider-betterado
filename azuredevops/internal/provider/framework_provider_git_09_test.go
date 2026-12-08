//go:build all || provider_framework

package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/require"
)

// TestFrameworkProvider_HasGit09DataSources asserts that the data sources of the git-09 package are registered (its resource, betterado_git_pull_request_iteration_status, was removed before 3.0.0).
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
