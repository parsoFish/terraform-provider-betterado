package client

import (
	"context"
	"fmt"
	"net/url"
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
// organisation URL (https://dev.azure.com/<org> -> https://<host>.dev.azure.com/<org>).
func featureManagementHostURL(organizationURL, host string) (string, error) {
	known := false
	for _, h := range FeatureManagementServiceHosts {
		if h == host {
			known = true
			break
		}
	}
	if !known {
		return "", fmt.Errorf("unknown service host %q: expected one of %s", host, strings.Join(FeatureManagementServiceHosts, ", "))
	}

	parsed, err := url.Parse(strings.TrimRight(organizationURL, "/"))
	if err != nil {
		return "", fmt.Errorf("parsing organization URL: %w", err)
	}
	if !strings.EqualFold(parsed.Hostname(), "dev.azure.com") {
		return "", fmt.Errorf("service host %q can only be derived for organizations on dev.azure.com, got host %q", host, parsed.Hostname())
	}
	org := strings.Trim(parsed.Path, "/")
	if org == "" || strings.Contains(org, "/") {
		return "", fmt.Errorf("organization URL %q must be of the form https://dev.azure.com/<organization>", organizationURL)
	}
	if host == FeatureManagementOrgHost {
		return "https://dev.azure.com/" + org, nil
	}
	return fmt.Sprintf("https://%s.dev.azure.com/%s", host, org), nil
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
