//go:build all || auditstreams

package client

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuditStreams_HostIsDerivedFromTheOrganisation(t *testing.T) {
	got, err := organizationServiceHostURL("https://dev.azure.com/contoso/", auditServiceHost)
	require.NoError(t, err)
	assert.Equal(t, "https://auditservice.dev.azure.com/contoso", got)
}

func TestAuditStreams_ClientFailsWithTheReasonOffDevAzureCom(t *testing.T) {
	c := newAuditStreamsClient(nil, "https://tfs.contoso.test/tfs/DefaultCollection")
	_, err := c.GetStream(t.Context(), 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "auditservice")
}
