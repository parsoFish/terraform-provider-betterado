package client

import (
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthauthorizations"
)

// newOAuthAuthorizationsClient binds an OAuth authorizations client to the
// vssps host of the organisation, with the same fallback as newAdvancedSecurityClient.
func newOAuthAuthorizationsClient(authProvider azuredevops.AuthProvider, organizationURL string) oauthauthorizations.Client {
	connection, err := newOrganizationServiceHostConnection(authProvider, organizationURL, vsspsHost)
	if err != nil {
		return oauthauthorizations.UnavailableClient{Err: err}
	}
	return oauthauthorizations.NewClient(connection)
}
