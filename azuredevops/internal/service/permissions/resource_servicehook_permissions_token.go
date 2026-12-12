package permissions

import (
	"context"
	"fmt"
	"strings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

const servicehookPermissionsTokenRoot = "PublisherSecurity"

// servicehookPermissionsToken is the ACL token of the service hooks namespace: the organisation-wide
// token, or the token of one project.
func servicehookPermissionsToken(projectID string) string {
	if projectID == "" {
		return servicehookPermissionsTokenRoot
	}
	return servicehookPermissionsTokenRoot + "/" + projectID
}

// servicehookPermissionsParseID splits the import ID "<acl token>/<principal>"; the project is empty for
// the organisation-wide token.
func servicehookPermissionsParseID(id string) (projectID, principal string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("import ID %q must be <acl token>/<principal descriptor>, for example %s/<project ID>/<principal>", id, servicehookPermissionsTokenRoot)
	}
	token, principal := id[:i], id[i+1:]
	if strings.TrimSpace(principal) == "" {
		return "", "", fmt.Errorf("import ID %q has an empty principal", id)
	}
	if token == servicehookPermissionsTokenRoot {
		return "", principal, nil
	}
	projectID, found := strings.CutPrefix(token, servicehookPermissionsTokenRoot+"/")
	if !found || !permissionsUUIDRegex.MatchString(projectID) {
		return "", "", fmt.Errorf("import ID %q: the ACL token %q must be %s or %s/<project ID>", id, token, servicehookPermissionsTokenRoot, servicehookPermissionsTokenRoot)
	}
	return projectID, principal, nil
}

// newServicehookPermissionsNamespace builds the service hooks security namespace for the token of a
// project, or of the organisation when projectID is empty.
func newServicehookPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, projectID string) (*securityhelper.SecurityNamespace, error) {
	token := servicehookPermissionsToken(projectID)
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		securityhelper.SecurityNamespaceIDValues.ServiceHooks,
		func(_ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}
