package permissions

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// libraryPermissionsTokenPrefix starts the ACL token of a project's library.
const libraryPermissionsTokenPrefix = "Library/"

// libraryPermissionsToken is the ACL token of a project's library.
func libraryPermissionsToken(projectID string) string {
	return libraryPermissionsTokenPrefix + projectID
}

// libraryPermissionsProjectFromToken is libraryPermissionsToken backwards.
func libraryPermissionsProjectFromToken(token string) (string, error) {
	projectID, ok := strings.CutPrefix(token, libraryPermissionsTokenPrefix)
	if !ok {
		return "", fmt.Errorf("ACL token %q does not start with %q", token, libraryPermissionsTokenPrefix)
	}
	if _, err := uuid.Parse(projectID); err != nil {
		return "", fmt.Errorf("the project part of ACL token %q is not a UUID", token)
	}
	return projectID, nil
}

// parseLibraryPermissionsID splits the resource ID "<token>/<principal>". The token
// holds a slash and the principal (a subject descriptor) holds none, so the ID is
// split at its last slash.
func parseLibraryPermissionsID(id string) (token, principal string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("unexpected ID format (%q), expected: Library/<project id>/<principal descriptor>", id)
	}
	return id[:i], id[i+1:], nil
}

// newLibraryPermissionsNamespace opens the library security namespace on the token of a project.
func newLibraryPermissionsNamespace(c *client.AggregatedClient, projectID string) (*securityhelper.SecurityNamespace, error) {
	token := libraryPermissionsToken(projectID)
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.Library,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}
