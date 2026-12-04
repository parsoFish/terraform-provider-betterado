package testutils

import (
	tfprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	internalprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
)

// GetProviderFactories returns a ProtoV6ProviderFactories map that serves the
// pure framework provider for use in acceptance tests. This replaces the former
// GetMuxedProviderFactories which used tf5to6server and tf6muxserver.
//
// When AZDO_TEST_PROJECT_POOL=1 the betterado_project resource it serves creates
// by restoring a soft-deleted fixture project (see project_pool.go); without the
// variable it is exactly the provider the plugin serves.
func GetProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return providerFactories(ProjectPoolEnabled())
}

// GetProviderFactoriesNoPool is GetProviderFactories that never wraps the project
// resource, whatever the environment says. The tests of the project resource use it:
// they exist to prove real creation.
func GetProviderFactoriesNoPool() map[string]func() (tfprotov6.ProviderServer, error) {
	return providerFactories(false)
}

func providerFactories(pool bool) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"betterado": providerserver.NewProtocol6WithError(newAcceptanceProvider(pool)),
	}
}

// newAcceptanceProvider returns the framework provider, wrapped for the project
// pool only when pool is true.
func newAcceptanceProvider(pool bool) tfprovider.Provider {
	inner := internalprovider.NewFrameworkProvider("test")
	if !pool {
		return inner
	}
	concrete, ok := inner.(*internalprovider.BetteradoFrameworkProvider)
	if !ok {
		panic("project pool: the framework provider is not a *BetteradoFrameworkProvider")
	}
	return &poolProvider{BetteradoFrameworkProvider: concrete}
}
