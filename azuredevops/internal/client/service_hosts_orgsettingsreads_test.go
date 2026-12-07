//go:build all || client

package client

import (
	"context"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgsettingsreads"
	"github.com/stretchr/testify/assert"
)

func TestNewOrgSettingsReadsClient_OrganizationOnAServerIsUnavailableNotAnError(t *testing.T) {
	c := newOrgSettingsReadsClient(azuredevops.NewAuthProviderPAT("x"), "https://tfs.contoso.example/DefaultCollection")
	_, err := c.ListAuditStreams(context.Background())
	assert.ErrorContains(t, err, "dev.azure.com")
}

func TestNewOrgSettingsReadsClient_OrganizationOnServicesGetsARealClient(t *testing.T) {
	c := newOrgSettingsReadsClient(azuredevops.NewAuthProviderPAT("x"), "https://dev.azure.com/contoso")
	_, unavailable := c.(orgsettingsreads.UnavailableClient)
	assert.False(t, unavailable)
}
