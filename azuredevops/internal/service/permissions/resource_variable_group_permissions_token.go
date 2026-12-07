package permissions

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

const (
	// variableGroupPermissionsTokenPrefix starts the ACL token of a project's library.
	variableGroupPermissionsTokenPrefix = "Library/"
	// variableGroupPermissionsTokenInfix sits between the project and the variable group in the token.
	variableGroupPermissionsTokenInfix = "/VariableGroup/"
)

// variableGroupPermissionsToken is the ACL token of one variable group.
func variableGroupPermissionsToken(projectID, variableGroupID string) string {
	return variableGroupPermissionsTokenPrefix + projectID + variableGroupPermissionsTokenInfix + variableGroupID
}

// variableGroupPermissionsFromToken is variableGroupPermissionsToken backwards.
func variableGroupPermissionsFromToken(token string) (projectID, variableGroupID string, err error) {
	rest, ok := strings.CutPrefix(token, variableGroupPermissionsTokenPrefix)
	if !ok {
		return "", "", fmt.Errorf("ACL token %q does not start with %q", token, variableGroupPermissionsTokenPrefix)
	}
	projectID, variableGroupID, ok = strings.Cut(rest, variableGroupPermissionsTokenInfix)
	if !ok {
		return "", "", fmt.Errorf("ACL token %q does not hold %q", token, strings.Trim(variableGroupPermissionsTokenInfix, "/"))
	}
	if _, err := uuid.Parse(projectID); err != nil {
		return "", "", fmt.Errorf("the project part of ACL token %q is not a UUID", token)
	}
	if variableGroupID == "" || strings.Contains(variableGroupID, "/") {
		return "", "", fmt.Errorf("the variable group part of ACL token %q is empty or holds a slash", token)
	}
	return projectID, variableGroupID, nil
}

// parseVariableGroupPermissionsID splits the resource ID "<token>/<principal>". The
// token holds slashes and the principal (a subject descriptor) holds none, so the ID
// is split at its last slash.
func parseVariableGroupPermissionsID(id string) (token, principal string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("unexpected ID format (%q), expected: Library/<project id>/VariableGroup/<variable group id>/<principal descriptor>", id)
	}
	return id[:i], id[i+1:], nil
}

// newVariableGroupPermissionsNamespace opens the library security namespace on the token of a variable group.
func newVariableGroupPermissionsNamespace(c *client.AggregatedClient, projectID, variableGroupID string) (*securityhelper.SecurityNamespace, error) {
	token := variableGroupPermissionsToken(projectID, variableGroupID)
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.Library,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}
