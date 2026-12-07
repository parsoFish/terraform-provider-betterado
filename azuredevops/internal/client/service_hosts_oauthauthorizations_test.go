//go:build all || client

package client

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewOAuthAuthorizationsClient_FallsBackToAnErrorForOtherHosts(t *testing.T) {
	_, err := newOAuthAuthorizationsClient(nil, "https://tfs.fabrikam.example/tfs/DefaultCollection").ListAuthorizations(context.Background(), uuid.New())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dev.azure.com")

	assert.NotNil(t, newOAuthAuthorizationsClient(nil, "https://dev.azure.com/contoso"))
}
