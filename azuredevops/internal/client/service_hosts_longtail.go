package client

import (
	"fmt"
	"slices"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/orgurl"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tokenrevocationrules"
)

const (
	// advancedSecurityHost is the sub-domain of the Advanced Security service.
	advancedSecurityHost = "advsec"
	// vsspsHost is the sub-domain of the identity and token service.
	vsspsHost = "vssps"
)

// organizationServiceHostURL derives the base URL of a service host of the
// organisation, in the form its URL has (https://dev.azure.com/<org> ->
// https://<host>.dev.azure.com/<org>, https://<org>.visualstudio.com ->
// https://<org>.<host>.visualstudio.com). Only Azure DevOps Services has these
// hosts: any other URL gets the diagnostic of orgurl.NotServicesError. A path after the
// organization (https://<org>.visualstudio.com/DefaultCollection, a legacy shape) is ignored, as
// in every other reader of the organization URL: they all use orgurl.Parse.
func organizationServiceHostURL(organizationURL, host string) (string, error) {
	org, err := orgurl.Parse(organizationURL)
	if err != nil {
		return "", fmt.Errorf("the %s service host: %w", host, err)
	}
	return org.ServiceURL(host)
}

// knownServiceHostURL is organizationServiceHostURL for a host that must be one of known;
// orgHost names the organisation host itself.
func knownServiceHostURL(organizationURL, host string, known []string, orgHost string) (string, error) {
	if !slices.Contains(known, host) {
		return "", fmt.Errorf("unknown service host %q: expected one of %s", host, strings.Join(known, ", "))
	}
	if host == orgHost {
		host = ""
	}
	return organizationServiceHostURL(organizationURL, host)
}

// newOrganizationServiceHostConnection opens a connection, with the
// organisation's credentials, to a service host of the organisation.
func newOrganizationServiceHostConnection(authProvider azuredevops.AuthProvider, organizationURL, host string) (*azuredevops.Connection, error) {
	baseURL, err := organizationServiceHostURL(organizationURL, host)
	if err != nil {
		return nil, err
	}
	connection := &azuredevops.Connection{
		AuthProvider:            authProvider,
		BaseUrl:                 strings.ToLower(baseURL),
		SuppressFedAuthRedirect: true,
	}
	setUserAgent(connection)
	return connection, nil
}

// newAdvancedSecurityClient binds an Advanced Security client to the advsec
// host of the organisation. An organisation that has no such host gets a client
// that fails with the reason when it is used, so that configuring the provider
// never depends on it.
func newAdvancedSecurityClient(authProvider azuredevops.AuthProvider, organizationURL string) advancedsecurity.Client {
	connection, err := newOrganizationServiceHostConnection(authProvider, organizationURL, advancedSecurityHost)
	if err != nil {
		return advancedsecurity.UnavailableClient{Err: err}
	}
	return advancedsecurity.NewClient(connection)
}

// newTokenRevocationRulesClient binds a token revocation rules client to the
// vssps host of the organisation, with the same fallback as newAdvancedSecurityClient.
func newTokenRevocationRulesClient(authProvider azuredevops.AuthProvider, organizationURL string) tokenrevocationrules.Client {
	connection, err := newOrganizationServiceHostConnection(authProvider, organizationURL, vsspsHost)
	if err != nil {
		return tokenrevocationrules.UnavailableClient{Err: err}
	}
	return tokenrevocationrules.NewClient(connection)
}
