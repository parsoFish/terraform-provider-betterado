package client

import (
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/profile"
)

// VSSPSHostClients groups the identity-service clients bound to one VSSPS host.
type VSSPSHostClients struct {
	Accounts accounts.Client
	Profile  profile.Client
}

// VSSPSHostClientFactory builds the accounts and profile clients for the VSSPS
// host named by baseURL (for example https://vssps.dev.azure.com/<org>), with
// the credentials, user agent and transport policy of the provider connection.
// Location-service discovery is deferred to the first call.
type VSSPSHostClientFactory func(baseURL string) VSSPSHostClients

// newVSSPSHostClientFactory returns a factory that opens a connection (same
// credentials as the organisation connection) to a VSSPS host.
func newVSSPSHostClientFactory(authProvider azuredevops.AuthProvider) VSSPSHostClientFactory {
	return func(baseURL string) VSSPSHostClients {
		connection := &azuredevops.Connection{
			AuthProvider:            authProvider,
			BaseUrl:                 strings.ToLower(strings.TrimRight(baseURL, "/")),
			SuppressFedAuthRedirect: true,
		}
		setUserAgent(connection)
		sdkClient := connection.GetClientByUrl(connection.BaseUrl)
		return VSSPSHostClients{
			Accounts: &accounts.ClientImpl{Client: *sdkClient},
			Profile:  &profile.ClientImpl{Client: *sdkClient},
		}
	}
}
