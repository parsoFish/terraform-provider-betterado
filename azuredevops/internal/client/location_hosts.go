package client

import (
	"context"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
)

// LocationOrgHost is the service host of the organisation itself (dev.azure.com).
const LocationOrgHost = "dev"

// LocationServiceHosts lists the service hosts of an organisation that each
// serve their own resource area list (the host name is the sub-domain in front
// of dev.azure.com).
var LocationServiceHosts = []string{
	LocationOrgHost,
	"vsrm",
	"feeds",
	"vssps",
	"vsaex",
	"extmgmt",
	"auditservice",
}

// LocationHostClientFactory builds a location service client bound to the named
// service host of the organisation.
type LocationHostClientFactory func(ctx context.Context, host string) (location.Client, error)

// locationHostURL derives the base URL of a service host from the organisation
// URL, in the form that URL has (https://dev.azure.com/<org> -> https://<host>.dev.azure.com/<org>,
// https://<org>.visualstudio.com -> https://<org>.<host>.visualstudio.com).
func locationHostURL(organizationURL, host string) (string, error) {
	return knownServiceHostURL(organizationURL, host, LocationServiceHosts, LocationOrgHost)
}

// newLocationHostClientFactory returns a factory that opens a connection (same
// credentials as the organisation connection) to a service host and binds a
// location client to it. No request is sent until the client is used.
func newLocationHostClientFactory(authProvider azuredevops.AuthProvider, organizationURL string) LocationHostClientFactory {
	return func(ctx context.Context, host string) (location.Client, error) {
		baseURL, err := locationHostURL(organizationURL, host)
		if err != nil {
			return nil, err
		}
		connection := &azuredevops.Connection{
			AuthProvider:            authProvider,
			BaseUrl:                 strings.ToLower(baseURL),
			SuppressFedAuthRedirect: true,
		}
		setUserAgent(connection)
		return location.NewClient(ctx, connection), nil
	}
}
