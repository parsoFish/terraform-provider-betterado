//go:build all

package client

import (
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/httptimeout"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewConnection_BoundsEveryRequestAndKeepsTheSharedSettings(t *testing.T) {
	c := newConnection(nil, "https://dev.azure.com/contoso")
	require.NotNil(t, c.Timeout, "a connection without a bound waits for ever on a hung connection")
	assert.Equal(t, httptimeout.RequestTimeout, *c.Timeout)
	assert.Equal(t, "https://dev.azure.com/contoso", c.BaseUrl)
	assert.True(t, c.SuppressFedAuthRedirect)
	assert.Contains(t, c.UserAgent, "terraform-provider-betterado/")
}
