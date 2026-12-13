package permissions

import (
	"context"
	"fmt"
	"strings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

const serviceendpointPermissionsTokenRoot = "endpoints/"

// buildServiceEndpointPermissionsToken builds the ACL token of the service
// endpoints namespace:
//
//	endpoints/#ProjectID#
//	endpoints/#ProjectID#/#ServiceEndpointID#
func buildServiceEndpointPermissionsToken(projectID, serviceEndpointID string) string {
	token := serviceendpointPermissionsTokenRoot + projectID
	if serviceEndpointID != "" {
		token += "/" + serviceEndpointID
	}
	return token
}

// parseServiceEndpointPermissionsToken is buildServiceEndpointPermissionsToken
// backwards: it recovers the project and the service endpoint (empty for the
// project-wide token) from an ACL token.
func parseServiceEndpointPermissionsToken(token string) (projectID, serviceEndpointID string, err error) {
	if !strings.HasPrefix(token, serviceendpointPermissionsTokenRoot) {
		return "", "", fmt.Errorf("ACL token %q does not start with %q", token, serviceendpointPermissionsTokenRoot)
	}
	segments := strings.Split(strings.TrimPrefix(token, serviceendpointPermissionsTokenRoot), "/")
	if len(segments) > 2 {
		return "", "", fmt.Errorf("ACL token %q is not a project or service endpoint token (expected %s<project ID>[/<service endpoint ID>])", token, serviceendpointPermissionsTokenRoot)
	}
	if !permissionsUUIDRegex.MatchString(segments[0]) {
		return "", "", fmt.Errorf("the project part of ACL token %q is not a UUID", token)
	}
	projectID = segments[0]
	if len(segments) == 2 {
		if !permissionsUUIDRegex.MatchString(segments[1]) {
			return "", "", fmt.Errorf("the service endpoint part of ACL token %q is not a UUID", token)
		}
		serviceEndpointID = segments[1]
	}
	return projectID, serviceEndpointID, nil
}

// parseServiceEndpointPermissionsID splits the resource ID "<token>/<principal>".
// The token holds slashes and the principal (a subject descriptor) holds none, so
// the ID is split at its last slash.
func parseServiceEndpointPermissionsID(id string) (token, principal string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("unexpected ID format (%q), expected: <acl token>/<principal descriptor>", id)
	}
	return id[:i], id[i+1:], nil
}

// newServiceEndpointPermissionsNamespace builds the service endpoints security namespace for the
// token of a project or of one service endpoint (a null or unknown value reads as "").
func newServiceEndpointPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, projectID, serviceEndpointID string) (*securityhelper.SecurityNamespace, error) {
	token := buildServiceEndpointPermissionsToken(projectID, serviceEndpointID)
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		securityhelper.SecurityNamespaceIDValues.ServiceEndpoints,
		func(_ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}
