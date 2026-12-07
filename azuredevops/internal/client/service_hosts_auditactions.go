package client

import (
	"context"
	"errors"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/audit"
)

// auditActionsServiceHost is the sub-domain of the audit service.
const auditActionsServiceHost = "auditservice"

// AuditActionsLister lists the auditable actions of the organisation. It is the
// part of the audit SDK client the audit actions data source needs.
type AuditActionsLister interface {
	GetActions(ctx context.Context, args audit.GetActionsArgs) (*[]audit.AuditActionInfo, error)
}

// newAuditActionsClient binds the audit SDK client to the auditservice host of
// the organisation. An organisation that has no such host gets a client that
// fails with the reason when it is used, so that configuring the provider never
// depends on it.
func newAuditActionsClient(authProvider azuredevops.AuthProvider, organizationURL string) AuditActionsLister {
	connection, err := newOrganizationServiceHostConnection(authProvider, organizationURL, auditActionsServiceHost)
	if err != nil {
		return auditActionsUnavailableClient{err: err}
	}
	return &audit.ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl)}
}

// auditActionsUnavailableClient answers every call with err. It stands in where
// the organisation has no auditservice host (Azure DevOps Server).
type auditActionsUnavailableClient struct{ err error }

func (u auditActionsUnavailableClient) GetActions(context.Context, audit.GetActionsArgs) (*[]audit.AuditActionInfo, error) {
	if u.err != nil {
		return nil, u.err
	}
	return nil, errors.New("the audit actions catalog is not available")
}
