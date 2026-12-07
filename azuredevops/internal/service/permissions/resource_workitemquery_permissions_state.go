package permissions

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// workitemqueryPermissionsTokenPrefix starts every ACL token of the query namespace.
const workitemqueryPermissionsTokenPrefix = "$/"

var (
	workitemqueryPermissionsUUIDRegex     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	workitemqueryPermissionsNotBlankRegex = regexp.MustCompile(`\S`)
)

// workitemqueryPermissionsNullTimeouts is the value of an unset timeouts block.
func workitemqueryPermissionsNullTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
	})}
}

// workitemqueryPermissionsSplitID splits a resource ID, "<acl token>/<principal>",
// into its parts. The token holds slashes (`$/<project>/<query>/...`) and a subject
// descriptor holds none, so the split is made at the last slash.
func workitemqueryPermissionsSplitID(id string) (token, principal string, err error) {
	idx := strings.LastIndex(id, "/")
	if !strings.HasPrefix(id, workitemqueryPermissionsTokenPrefix) || idx <= len(workitemqueryPermissionsTokenPrefix) || idx == len(id)-1 {
		return "", "", fmt.Errorf("invalid ID %q: expected \"$/<project id>[/<query id>...]/<principal descriptor>\"", id)
	}
	return id[:idx], id[idx+1:], nil
}

// workitemqueryPermissionsTokenParts returns the project ID of a query ACL token
// and the IDs of the queries below the project, outermost first.
func workitemqueryPermissionsTokenParts(token string) (projectID string, queryIDs []string) {
	parts := strings.Split(strings.TrimPrefix(token, workitemqueryPermissionsTokenPrefix), "/")
	return parts[0], parts[1:]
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
	if !workitemqueryPermissionsUUIDRegex.MatchString(parsed.ProjectID) {
		return parsed, fmt.Errorf("invalid import ID %q: %q is not a project ID", id, parsed.ProjectID)
	}
	if !workitemqueryPermissionsNotBlankRegex.MatchString(parsed.Principal) {
		return parsed, fmt.Errorf("invalid import ID %q: the principal descriptor is empty", id)
	}
	for _, segment := range parsed.Segments {
		if !workitemqueryPermissionsNotBlankRegex.MatchString(segment) {
			return parsed, fmt.Errorf("invalid import ID %q: empty path segment", id)
		}
	}
	return parsed, nil
}

// workitemqueryPermissionsMapValue turns a permission map into a framework map;
// a nil map (the service sent no such information) is a null map.
func workitemqueryPermissionsMapValue(ctx context.Context, perms map[string]string) (types.Map, diag.Diagnostics) {
	if perms == nil {
		return types.MapNull(types.StringType), nil
	}
	return types.MapValueFrom(ctx, types.StringType, perms)
}

// workitemqueryPermissionsKeepCase maps the permissions the service reports onto the
// keys the state manages. A value that differs from the managed one only in case keeps
// the managed spelling: the service answers "allow" for a config that says "Allow".
func workitemqueryPermissionsKeepCase(managed, reported map[string]string) map[string]string {
	out := make(map[string]string, len(managed))
	for action := range managed {
		got, ok := reported[action]
		if !ok {
			// An action the namespace does not report is not set.
			got = workitemqueryPermissionNotSet
		}
		if strings.EqualFold(managed[action], got) {
			got = managed[action]
		}
		out[action] = got
	}
	return out
}
