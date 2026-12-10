package client

import (
	"context"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
)

// FeatureManagementOrgHost is the service host the default
// FeatureManagementClient is bound to: the organisation host itself.
const FeatureManagementOrgHost = "dev"

// FeatureManagementServiceHosts lists the service hosts of an organisation that
// serve their own FeatureManagement definitions (the host name is the sub-domain
// in front of dev.azure.com).
var FeatureManagementServiceHosts = []string{
	FeatureManagementOrgHost,
	"vsrm",
	"feeds",
	"vssps",
	"vsaex",
	"extmgmt",
	"auditservice",
}

// FeatureManagementHostClientFactory builds a feature management client bound
// to the named service host of the organisation.
type FeatureManagementHostClientFactory func(ctx context.Context, host string) (featuremanagement.Client, error)

// featureManagementHostURL derives the base URL of a service host from the
// organisation URL, in the form that URL has (see locationHostURL).
func featureManagementHostURL(organizationURL, host string) (string, error) {
	return knownServiceHostURL(organizationURL, host, FeatureManagementServiceHosts, FeatureManagementOrgHost)
}

// newFeatureManagementHostClientFactory returns a factory that opens a
// connection (same credentials as the organisation connection) to a service host.
func newFeatureManagementHostClientFactory(authProvider azuredevops.AuthProvider, organizationURL string) FeatureManagementHostClientFactory {
	return func(ctx context.Context, host string) (featuremanagement.Client, error) {
		baseURL, err := featureManagementHostURL(organizationURL, host)
		if err != nil {
			return nil, err
		}
		connection := &azuredevops.Connection{
			AuthProvider:            authProvider,
			BaseUrl:                 strings.ToLower(baseURL),
			SuppressFedAuthRedirect: true,
		}
		setUserAgent(connection)
		return featuremanagement.NewClient(ctx, connection), nil
	}
}
