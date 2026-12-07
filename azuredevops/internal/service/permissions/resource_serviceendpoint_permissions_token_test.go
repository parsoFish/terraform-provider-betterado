//go:build all || permissions

package permissions

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServiceEndpointPermissionsToken_roundTrip(t *testing.T) {
	for _, endpointID := range []string{"", serviceendpointPermissionsTestEndpoint} {
		token := buildServiceEndpointPermissionsToken(serviceendpointPermissionsTestProject, endpointID)

		project, endpoint, err := parseServiceEndpointPermissionsToken(token)

		require.NoError(t, err, token)
		assert.Equal(t, serviceendpointPermissionsTestProject, project)
		assert.Equal(t, endpointID, endpoint)
	}
}

func TestServiceEndpointPermissionsToken_rejectsOtherShapes(t *testing.T) {
	for _, token := range []string{
		"",
		"repoV2/" + serviceendpointPermissionsTestProject,
		"endpoints/not-a-uuid",
		"endpoints/" + serviceendpointPermissionsTestProject + "/not-a-uuid",
		"endpoints/" + serviceendpointPermissionsTestProject + "/" + serviceendpointPermissionsTestEndpoint + "/extra",
	} {
		_, _, err := parseServiceEndpointPermissionsToken(token)
		assert.Error(t, err, "token %q", token)
	}
}

func TestServiceEndpointPermissionsID_splitsAtTheLastSlash(t *testing.T) {
	token := "endpoints/" + serviceendpointPermissionsTestProject + "/" + serviceendpointPermissionsTestEndpoint

	gotToken, principal, err := parseServiceEndpointPermissionsID(token + "/" + serviceendpointPermissionsTestGroup)

	require.NoError(t, err)
	assert.Equal(t, token, gotToken)
	assert.Equal(t, serviceendpointPermissionsTestGroup, principal)
}

func TestServiceEndpointPermissionsID_rejectsMalformedIDs(t *testing.T) {
	for _, id := range []string{"", "nogroup", "/principal", "token/"} {
		_, _, err := parseServiceEndpointPermissionsID(id)
		assert.Error(t, err, "id %q", id)
	}
}
