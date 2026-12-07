package client

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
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
// organisation (https://dev.azure.com/<org> -> https://<host>.dev.azure.com/<org>).
// Only organisations on dev.azure.com have these hosts.
func organizationServiceHostURL(organizationURL, host string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(organizationURL, "/"))
	if err != nil {
		return "", fmt.Errorf("parsing organization URL: %w", err)
	}
	if !strings.EqualFold(parsed.Hostname(), "dev.azure.com") {
		return "", fmt.Errorf("the %s service host can only be derived for organizations on dev.azure.com, got host %q", host, parsed.Hostname())
	}
	org := strings.Trim(parsed.Path, "/")
	if org == "" || strings.Contains(org, "/") {
		return "", fmt.Errorf("organization URL %q must be of the form https://dev.azure.com/<organization>", organizationURL)
	}
	return fmt.Sprintf("https://%s.dev.azure.com/%s", host, org), nil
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
