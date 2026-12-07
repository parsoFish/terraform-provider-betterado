package client

import (
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgsettingsreads"
)

// orgSettingsReadsAuditHost is the sub-domain of the audit service.
const orgSettingsReadsAuditHost = "auditservice"

// newOrgSettingsReadsClient binds the organisation settings read client to the
// auditservice host, the vssps host and the organisation itself. An
// organisation that has no such hosts gets a client that fails with the reason
// when it is used, so that configuring the provider never depends on it.
func newOrgSettingsReadsClient(authProvider azuredevops.AuthProvider, organizationURL string) orgsettingsreads.Client {
	audit, err := newOrganizationServiceHostConnection(authProvider, organizationURL, orgSettingsReadsAuditHost)
	if err != nil {
		return orgsettingsreads.UnavailableClient{Err: err}
	}
	vssps, err := newOrganizationServiceHostConnection(authProvider, organizationURL, vsspsHost)
	if err != nil {
		return orgsettingsreads.UnavailableClient{Err: err}
	}
	organization := &azuredevops.Connection{
		AuthProvider:            authProvider,
		BaseUrl:                 strings.TrimRight(organizationURL, "/"),
		SuppressFedAuthRedirect: true,
	}
	setUserAgent(organization)
	return orgsettingsreads.NewClient(audit, vssps, organization)
}
