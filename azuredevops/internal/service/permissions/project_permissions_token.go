package permissions

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// projectPermissionsTokenPrefix starts the ACL token of a project in the Project namespace.
const projectPermissionsTokenPrefix = "$PROJECT:vstfs:///Classification/TeamProject/"

// newProjectPermissionsNamespace builds the Project security namespace on the token of a project.
func newProjectPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, projectID string) (*securityhelper.SecurityNamespace, error) {
	token := projectPermissionsTokenPrefix + projectID
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		securityhelper.SecurityNamespaceIDValues.Project,
		func(_ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

// projectPermissionsParseID splits the import ID "<token>/<principal>".
func projectPermissionsParseID(id string) (projectID, principal string, err error) {
	if !strings.HasPrefix(id, projectPermissionsTokenPrefix) {
		return "", "", fmt.Errorf("import id %q must look like %s<project id>/<principal>", id, projectPermissionsTokenPrefix)
	}
	cut := strings.LastIndex(id, "/")
	token, principal := id[:cut], id[cut+1:]
	projectID = strings.TrimPrefix(token, projectPermissionsTokenPrefix)
	if _, err := uuid.Parse(projectID); err != nil {
		return "", "", fmt.Errorf("import id %q: the project id %q is not a UUID", id, projectID)
	}
	if strings.TrimSpace(principal) == "" {
		return "", "", fmt.Errorf("import id %q has no principal after the token", id)
	}
	return projectID, principal, nil
}
