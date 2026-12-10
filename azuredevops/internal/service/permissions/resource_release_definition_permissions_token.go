package permissions

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// releaseDefinitionPermissionsToken is the ACL token of the ReleaseManagement2 namespace: the project's
// token, or the token of one release definition ("<project id>/<release definition id>").
func releaseDefinitionPermissionsToken(projectID, definitionID string) string {
	if definitionID == "" {
		return projectID
	}
	return fmt.Sprintf("%s/%s", projectID, definitionID)
}

// newReleaseDefinitionPermissionsNamespace builds the ReleaseManagement2 security namespace on a token.
func newReleaseDefinitionPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, projectID, definitionID string) (*securityhelper.SecurityNamespace, error) {
	token := releaseDefinitionPermissionsToken(projectID, definitionID)
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		securityhelper.SecurityNamespaceIDValues.ReleaseManagement2,
		func(_ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

// releaseDefinitionPermissionsParseID splits `<token>/<principal>`. The token holds
// slashes itself (`<project id>` or `<project id>/<release definition id>`), so the
// principal is what follows the last one.
func releaseDefinitionPermissionsParseID(id string) (projectID string, definitionID *int64, principal string, err error) {
	cut := strings.LastIndex(id, "/")
	if cut <= 0 || cut == len(id)-1 {
		return "", nil, "", fmt.Errorf("unexpected ID format (%q), expected: <project id>[/<release definition id>]/<principal>", id)
	}
	token, principal := id[:cut], id[cut+1:]

	parts := strings.Split(token, "/")
	if len(parts) > 2 || !permissionsUUIDRegex.MatchString(parts[0]) {
		return "", nil, "", fmt.Errorf("the token part of %q must be <project id> or <project id>/<release definition id>", id)
	}
	if len(parts) == 2 {
		n, convErr := strconv.ParseInt(parts[1], 10, 64)
		if convErr != nil || n <= 0 {
			return "", nil, "", fmt.Errorf("the release definition id in %q is not a positive number", id)
		}
		definitionID = &n
	}
	return parts[0], definitionID, principal, nil
}
