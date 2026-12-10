//go:build all || client

package client

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOrganizationServiceHostURL(t *testing.T) {
	got, err := organizationServiceHostURL("https://dev.azure.com/contoso/", "advsec")
	require.NoError(t, err)
	assert.Equal(t, "https://advsec.dev.azure.com/contoso", got)

	got, err = organizationServiceHostURL("https://dev.azure.com/contoso", "vssps")
	require.NoError(t, err)
	assert.Equal(t, "https://vssps.dev.azure.com/contoso", got)
}

func TestOrganizationServiceHostURL_LegacyForm(t *testing.T) {
	got, err := organizationServiceHostURL("https://Contoso.visualstudio.com/", "advsec")
	require.NoError(t, err)
	assert.Equal(t, "https://contoso.advsec.visualstudio.com", got)
}

func TestOrganizationServiceHostURL_RejectsOtherHostsAndShapes(t *testing.T) {
	for _, organizationURL := range []string{
		"https://tfs.fabrikam.example/tfs/DefaultCollection",
		"https://dev.azure.com/",
		"https://dev.azure.com/contoso/extra",
	} {
		_, err := organizationServiceHostURL(organizationURL, "advsec")
		assert.Error(t, err, organizationURL)
	}
}

func TestNewOrganizationServiceHostConnection(t *testing.T) {
	connection, err := newOrganizationServiceHostConnection(nil, "https://dev.azure.com/Contoso", advancedSecurityHost)
	require.NoError(t, err)
	assert.Equal(t, "https://advsec.dev.azure.com/contoso", connection.BaseUrl)
	assert.True(t, connection.SuppressFedAuthRedirect)
}

func TestOrganizationServiceHostClients_FallBackToAnErrorForOtherHosts(t *testing.T) {
	_, err := newAdvancedSecurityClient(nil, "https://tfs.fabrikam.example/tfs/DefaultCollection").GetOrganizationEnablement(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dev.azure.com")

	_, err = newTokenRevocationRulesClient(nil, "https://tfs.fabrikam.example/tfs/DefaultCollection").ListRevocationRules(context.Background())
	require.Error(t, err)

	assert.NotNil(t, newAdvancedSecurityClient(nil, "https://dev.azure.com/contoso"))
	assert.NotNil(t, newTokenRevocationRulesClient(nil, "https://dev.azure.com/contoso"))
}
