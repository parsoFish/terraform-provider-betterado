//go:build all || client

package client

import (
	"context"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthhostauthorization"
	"github.com/stretchr/testify/assert"
)

func TestNewOAuthHostAuthorizationClient_ServicesHostsGetARealClientAndOthersAnUnavailableOne(t *testing.T) {
	organization := &azuredevops.Connection{BaseUrl: "https://dev.azure.com/contoso"}

	real := newOAuthHostAuthorizationClient(nil, "https://dev.azure.com/contoso", organization)
	assert.IsType(t, &oauthhostauthorization.ClientImpl{}, real)

	other := newOAuthHostAuthorizationClient(nil, "https://tfs.fabrikam.example/tfs/DefaultCollection", organization)
	_, err := other.HostID(context.Background())
	assert.Error(t, err)
}
