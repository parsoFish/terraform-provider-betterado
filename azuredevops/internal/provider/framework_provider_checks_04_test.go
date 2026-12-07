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

// TestFrameworkProvider_RegistersBranchControlCheck asserts the branch control check resource and
// its data source are registered, each once (checks-007).
func TestFrameworkProvider_RegistersBranchControlCheck(t *testing.T) {
	p := frameworkprovider.NewFrameworkProvider("test")
	prov, ok := p.(interface {
		Resources(context.Context) []func() resource.Resource
		DataSources(context.Context) []func() datasource.DataSource
	})
	require.True(t, ok, "framework provider must implement Resources() and DataSources()")

	count := func(typeName string, names []string) int {
		n := 0
		for _, name := range names {
			if name == typeName {
				n++
			}
		}
		return n
	}
	var resources, dataSources []string
	for _, factory := range prov.Resources(context.Background()) {
		var resp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		resources = append(resources, resp.TypeName)
	}
	for _, factory := range prov.DataSources(context.Background()) {
		var resp datasource.MetadataResponse
		factory().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
		dataSources = append(dataSources, resp.TypeName)
	}
	require.Equal(t, 1, count("betterado_check_branch_control", resources), "resource betterado_check_branch_control")
	require.Equal(t, 1, count("betterado_check_branch_control", dataSources), "data source betterado_check_branch_control")
}
