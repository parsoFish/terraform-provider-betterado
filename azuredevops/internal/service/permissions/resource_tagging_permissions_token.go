package permissions

import (
	"context"
	"fmt"
	"strings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// taggingTokenForProject is the ACL token of the tagging namespace: the project's
// root token, or the empty token for the organisation root.
func taggingTokenForProject(projectID string) string {
	if projectID == "" {
		return ""
	}
	return "/" + projectID
}

// taggingParseImportID splits "<token>/<principal>" at the last slash, because the
// token itself contains slashes. It returns the project id, empty for the root token.
func taggingParseImportID(id string) (projectID, principal string, err error) {
	idx := strings.LastIndex(id, "/")
	if idx < 0 {
		return "", "", fmt.Errorf("invalid import id %q: expected <token>/<principal descriptor>, for example /<project id>/<principal descriptor>", id)
	}
	token, principal := id[:idx], id[idx+1:]
	if strings.TrimSpace(principal) == "" {
		return "", "", fmt.Errorf("invalid import id %q: the principal descriptor after the last slash is empty", id)
	}
	if token == "" {
		return "", principal, nil
	}
	projectID = strings.TrimPrefix(token, "/")
	if projectID == token || strings.Contains(projectID, "/") || !permissionsUUIDRegex.MatchString(projectID) {
		return "", "", fmt.Errorf("invalid import id %q: the token %q must be empty or /<project id>", id, token)
	}
	return projectID, principal, nil
}

// newTaggingPermissionsNamespace builds the Tagging security namespace on the token of a project, or on the
// organisation root when projectID is empty.
func newTaggingPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, projectID string) (*securityhelper.SecurityNamespace, error) {
	token := taggingTokenForProject(projectID)
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		securityhelper.SecurityNamespaceIDValues.Tagging,
		func(_ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}
