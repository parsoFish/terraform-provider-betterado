//go:build all || client

package client

import (
	"context"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/audit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuditActionsClient_HostIsDerivedFromTheOrganisation(t *testing.T) {
	got, err := organizationServiceHostURL("https://dev.azure.com/contoso", auditActionsServiceHost)
	require.NoError(t, err)
	assert.Equal(t, "https://auditservice.dev.azure.com/contoso", got)
}

func TestAuditActionsClient_FailsWithTheReasonOffDevAzureCom(t *testing.T) {
	c := newAuditActionsClient(nil, "https://tfs.fabrikam.example/tfs/DefaultCollection")
	_, err := c.GetActions(context.Background(), audit.GetActionsArgs{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "auditservice")
}

func TestAuditActionsClient_BindsToTheOrganisation(t *testing.T) {
	c := newAuditActionsClient(nil, "https://dev.azure.com/contoso")
	_, ok := c.(*audit.ClientImpl)
	assert.True(t, ok, "got %T", c)
}
