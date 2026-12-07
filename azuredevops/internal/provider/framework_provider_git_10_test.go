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

func TestFrameworkProvider_RegistersGitPullRequestStatusResource(t *testing.T) {
	p, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	found := false
	for _, factory := range p.Resources(context.Background()) {
		var metaResp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		if metaResp.TypeName == "betterado_git_pull_request_status" {
			found = true
			break
		}
	}
	require.True(t, found, "framework provider must register betterado_git_pull_request_status")
}

func TestFrameworkProvider_RegistersGit10DataSources(t *testing.T) {
	p, ok := frameworkprovider.NewFrameworkProvider("test").(interface {
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement DataSources()")

	registered := map[string]bool{}
	for _, factory := range p.DataSources(context.Background()) {
		var metaResp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)
		registered[metaResp.TypeName] = true
	}
	for _, name := range []string{
		"betterado_git_pull_request_statuses",
		"betterado_git_pull_requests",
		"betterado_git_pushes",
		"betterado_git_repository_blob",
		"betterado_git_repository_branches",
	} {
		require.True(t, registered[name], "framework provider must register the data source %s", name)
	}
}
