//go:build all || provider_framework

package provider_test

import (
	"context"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/testhelper"
	"github.com/stretchr/testify/require"
)

const (
	movesProviderAddress = "registry.terraform.io/parsoFish/betterado"

	movesExtensionInstall      = "betterado_extension_install"
	movesResourceAuthorization = "betterado_resource_authorization"
	movesServiceEndpointAzDO   = "betterado_serviceendpoint_azuredevops"
)

// movesSourceStates is a state of each removed type as 2.0.2 wrote it.
var movesSourceStates = map[string]string{
	movesExtensionInstall: `{"id": "fabrikam/contoso-search", "publisher_id": "fabrikam", "extension_id": "contoso-search", "version": "4.2.1", "disabled": false}`,
	movesResourceAuthorization: `{"id": "0b1c9d14-7f8f-4d2c-8d46-6b9a3c1f4e27", "project_id": "5f2c3a46-3b2b-4a39-9bf4-9d1d3cbbd5a1",
		"resource_id": "0b1c9d14-7f8f-4d2c-8d46-6b9a3c1f4e27", "definition_id": null, "type": "endpoint", "authorized": true}`,
	movesServiceEndpointAzDO: `{"id": "7d6e5c10-2a4b-4c73-8e55-0b0a8c9d1e22", "project_id": "5f2c3a46-3b2b-4a39-9bf4-9d1d3cbbd5a1",
		"service_endpoint_name": "Fabrikam run pipeline", "description": "Managed by Terraform", "org_url": "https://dev.azure.com/fabrikam",
		"release_api_url": "https://vsrm.dev.azure.com/fabrikam", "personal_access_token": "fixture-token", "authorization": {"scheme": "Token"}}`,
}

// movesTargets is each type that takes over a removed type, and the type it takes over.
var movesTargets = map[string]string{
	"betterado_extension":                   movesExtensionInstall,
	"betterado_pipeline_authorization":      movesResourceAuthorization,
	"betterado_serviceendpoint_runpipeline": movesServiceEndpointAzDO,
}

// TestFrameworkProvider_OnlyTheReplacementsAcceptAMove holds that, among the resources the provider
// serves, exactly the three replacements of the removed types have a state mover, so a mover on
// any other type fails here, and that each replacement accepts its own removed type and skips
// the others, through the framework's own move path.
func TestFrameworkProvider_OnlyTheReplacementsAcceptAMove(t *testing.T) {
	ctx := context.Background()
	prov := frameworkprovider.NewFrameworkProvider("test")
	withResources, ok := prov.(interface {
		Resources(context.Context) []func() resource.Resource
	})
	require.True(t, ok, "framework provider must implement Resources()")

	var withMovers []string
	for _, factory := range withResources.Resources(ctx) {
		r := factory()
		movable, ok := r.(resource.ResourceWithMoveState)
		if !ok {
			continue
		}
		if len(movable.MoveState(ctx)) == 0 {
			continue
		}
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
		withMovers = append(withMovers, meta.TypeName)
	}
	sort.Strings(withMovers)
	want := make([]string, 0, len(movesTargets))
	for target := range movesTargets {
		want = append(want, target)
	}
	sort.Strings(want)
	require.Equal(t, want, withMovers, "only the replacements of the removed types have a state mover")

	for target, intended := range movesTargets {
		for source, state := range movesSourceStates {
			out := testhelper.RunMoveStateOnProvider(t, prov, testhelper.MoveStateCall{
				TargetTypeName: target, SourceTypeName: source, SourceProviderAddress: movesProviderAddress, SourceStateJSON: state,
			})
			if source == intended {
				require.Empty(t, out.Diagnostics, "%s must accept %s", target, source)
				require.NotNil(t, out.Target, "%s must write a state moved from %s", target, source)
				continue
			}
			require.Nil(t, out.Target, "%s must not accept %s", target, source)
			require.True(t, out.HasError(), "%s must report that no mover matched %s", target, source)
		}
	}
}
