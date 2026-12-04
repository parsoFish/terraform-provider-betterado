//go:build all || data_accounts

package client

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVSSPSHostClientFactory(t *testing.T) {
	factory := newVSSPSHostClientFactory(nil)
	require.NotNil(t, factory)

	clients := factory("https://vssps.dev.azure.com/contoso/")
	assert.NotNil(t, clients.Accounts)
	assert.NotNil(t, clients.Profile)

	other := factory("https://contoso.vssps.visualstudio.com")
	assert.NotNil(t, other.Accounts)
	assert.NotNil(t, other.Profile)
}
