package testutils

import (
	tfprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	internalprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
)

// GetProviderFactories returns the ProtoV6ProviderFactories map every acceptance test
// uses (GetMuxProviderFactories is this under its older name). It is the only place a
// provider is built for the tests, so the pool cannot be bypassed.
//
// When AZDO_TEST_PROJECT_POOL=1 the betterado_project resource it serves leases a
// standing project by rename and never creates or deletes one (see project_pool.go);
// without the variable it is exactly the provider the plugin serves.
func GetProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"betterado": providerserver.NewProtocol6WithError(newAcceptanceProvider(ProjectPoolEnabled())),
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
