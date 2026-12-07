package client

import (
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/auditstreams"
)

// auditServiceHost is the sub-domain of the audit service.
const auditServiceHost = "auditservice"

// newAuditStreamsClient binds an audit streams client to the auditservice host
// of the organisation. An organisation that has no such host gets a client that
// fails with the reason when it is used, so that configuring the provider never
// depends on it.
func newAuditStreamsClient(authProvider azuredevops.AuthProvider, organizationURL string) auditstreams.Client {
	connection, err := newOrganizationServiceHostConnection(authProvider, organizationURL, auditServiceHost)
	if err != nil {
		return auditstreams.UnavailableClient{Err: err}
	}
	return auditstreams.NewClient(connection)
}
