package client

import (
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthhostauthorization"
)

// newOAuthHostAuthorizationClient binds an OAuth host authorization client to
// the vssps host of the organisation (and to the organisation itself, for its
// host id), with the same fallback as newAdvancedSecurityClient.
func newOAuthHostAuthorizationClient(authProvider azuredevops.AuthProvider, organizationURL string, organization *azuredevops.Connection) oauthhostauthorization.Client {
	vssps, err := newOrganizationServiceHostConnection(authProvider, organizationURL, vsspsHost)
	if err != nil {
		return oauthhostauthorization.UnavailableClient{Err: err}
	}
	return oauthhostauthorization.NewClient(vssps, organization)
}
