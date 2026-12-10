package permissions

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// workitemqueryPermissionsTokenPrefix starts every ACL token of the query namespace.
const workitemqueryPermissionsTokenPrefix = "$/"

var workitemqueryPermissionsPathPattern = regexp.MustCompile(`^$|\S`)

// newWorkItemQueryPermissionsNamespaceForPath builds the query namespace for the token of a
// query folder or of the project's query root, resolving the path against the live hierarchy.
func newWorkItemQueryPermissionsNamespaceForPath(ctx context.Context, c *client.AggregatedClient, projectID, path string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		securityhelper.SecurityNamespaceIDValues.WorkItemQueryFolders,
		func(clients *client.AggregatedClient) (string, error) {
			aclToken := fmt.Sprintf("%s%s", workitemqueryPermissionsTokenPrefix, projectID)
			if path != "" {
				idList, err := getQueryIDsFromPath(ctx, clients.WorkItemTrackingClient, projectID, path)
				if err != nil {
					return "", err
				}
				aclToken = fmt.Sprintf("%s/%s", aclToken, strings.Join(*idList, "/"))
			}
			return aclToken, nil
		},
	)
}

// workitemqueryPermissionsGone reports that an error of opening the namespace says the query folder, or its
// project, no longer exists.
func workitemqueryPermissionsGone(err error) bool {
	return err != nil && (errors.Is(err, errWorkItemQueryNotFound) || utils.ResponseWasNotFound(err))
}

// workitemqueryPermissionsImportID is a parsed import ID.
type workitemqueryPermissionsImportID struct {
	ProjectID string
	// Segments are the path segments between the project and the principal: names
	// for the friendly form, query IDs (the first is Shared Queries) for a token.
	Segments  []string
	Principal string
	// FromToken is true when the ID was a resource ID (an ACL token and a principal).
	FromToken bool
}

// workitemqueryPermissionsParseImportID accepts the resource ID itself
// ("$/<project id>[/<query id>...]/<principal>") or the friendlier
// "<project id>[/<path>]/<principal>". The principal is always the last segment.
func workitemqueryPermissionsParseImportID(id string) (workitemqueryPermissionsImportID, error) {
	var parsed workitemqueryPermissionsImportID
	parts := strings.Split(strings.TrimSpace(id), "/")
	if len(parts) > 0 && parts[0] == "$" {
		parsed.FromToken = true
		parts = parts[1:]
	}
	if len(parts) < 2 {
		return parsed, fmt.Errorf("invalid import ID %q: expected \"<project id>[/<path>]/<principal descriptor>\" or a resource ID \"$/<project id>[/<query id>...]/<principal descriptor>\"", id)
	}
	parsed.ProjectID = parts[0]
	parsed.Principal = parts[len(parts)-1]
	parsed.Segments = parts[1 : len(parts)-1]
	if !permissionsUUIDRegex.MatchString(parsed.ProjectID) {
		return parsed, fmt.Errorf("invalid import ID %q: %q is not a project ID", id, parsed.ProjectID)
	}
	if !aclPermissionsNotBlankRegex.MatchString(parsed.Principal) {
		return parsed, fmt.Errorf("invalid import ID %q: the principal descriptor is empty", id)
	}
	for _, segment := range parsed.Segments {
		if !aclPermissionsNotBlankRegex.MatchString(segment) {
			return parsed, fmt.Errorf("invalid import ID %q: empty path segment", id)
		}
	}
	return parsed, nil
}

// workitemqueryPermissionsImportPath is the path of the query folder an import ID names: the friendly form
// carries it, a resource ID carries the ids of the folders, whose names are looked up.
func workitemqueryPermissionsImportPath(ctx context.Context, c *client.AggregatedClient, parsed workitemqueryPermissionsImportID) (string, error) {
	if !parsed.FromToken {
		return strings.Join(parsed.Segments, "/"), nil
	}
	names := make([]string, 0, len(parsed.Segments))
	for i, id := range parsed.Segments {
		if i == 0 {
			continue // Shared Queries, the root every path is relative to
		}
		query, err := c.WorkItemTrackingClient.GetQuery(ctx, workitemtracking.GetQueryArgs{Project: &parsed.ProjectID, Query: &id})
		if err != nil {
			return "", fmt.Errorf("looking up query %s of the token: %w", id, err)
		}
		if query == nil || query.Name == nil {
			return "", fmt.Errorf("query %s of the token has no name", id)
		}
		names = append(names, *query.Name)
	}
	if len(parsed.Segments) == 1 {
		return "/", nil
	}
	return strings.Join(names, "/"), nil
}

// workitemqueryPermissionsImportToken is the ACL token a resource ID carries ("" for the friendly form).
func workitemqueryPermissionsImportToken(parsed workitemqueryPermissionsImportID) string {
	if !parsed.FromToken {
		return ""
	}
	return workitemqueryPermissionsTokenPrefix + strings.Join(append([]string{parsed.ProjectID}, parsed.Segments...), "/")
}
