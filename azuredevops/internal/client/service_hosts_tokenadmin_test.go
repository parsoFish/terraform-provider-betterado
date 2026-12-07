//go:build all || client

package client

import (
	"context"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tokenadmin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewTokenAdminClient_BindsTheSDKClientForADevAzureComOrganization(t *testing.T) {
	c := newTokenAdminClient(nil, "https://dev.azure.com/Contoso")
	_, ok := c.(*tokenadmin.ClientImpl)
	require.True(t, ok, "got %T", c)
}

func TestNewTokenAdminClient_OtherHostsFailWhenUsed(t *testing.T) {
	c := newTokenAdminClient(nil, "https://tfs.fabrikam.example/tfs/DefaultCollection")
	descriptor := "aad.abc"
	_, err := c.ListPersonalAccessTokens(context.Background(), tokenadmin.ListPersonalAccessTokensArgs{SubjectDescriptor: &descriptor})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dev.azure.com")
	assert.Error(t, c.CreateRevocationRule(context.Background(), tokenadmin.CreateRevocationRuleArgs{}))
	assert.Error(t, c.RevokeAuthorizations(context.Background(), tokenadmin.RevokeAuthorizationsArgs{}))
}
