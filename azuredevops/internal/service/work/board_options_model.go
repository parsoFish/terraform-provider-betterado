package work

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// boardOptionsModel is the state of betterado_board_options.
type boardOptionsModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Board     types.String `tfsdk:"board"`
	Options   types.Map    `tfsdk:"options"`
}

// boardOptionsResourceID is the id of the resource: "<project_id>/<team_id>/<board>".
func boardOptionsResourceID(projectID, teamID, board string) string {
	return strings.Join([]string{projectID, teamID, board}, "/")
}

// boardOptionsParseImportID splits "<project_id>/<team_id>/<board>".
func boardOptionsParseImportID(id string) (projectID, teamID, board string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 3 {
		return "", "", "", fmt.Errorf("expected \"<project_id>/<team_id>/<board>\", got %q", id)
	}
	for i, label := range []string{"project_id", "team_id", "board"} {
		if strings.TrimSpace(parts[i]) == "" {
			return "", "", "", fmt.Errorf("the %s part of %q is empty", label, id)
		}
	}
	if !boardListsUUIDPattern.MatchString(parts[0]) || !boardListsUUIDPattern.MatchString(parts[1]) {
		return "", "", "", fmt.Errorf("project_id and team_id in %q must be UUIDs", id)
	}
	return parts[0], parts[1], parts[2], nil
}

// boardOptionsCheckEcho compares the options the service answers a write with the options that
// were written. The API reference does not say what the answer holds, so a key the answer leaves
// out is not a mismatch; a key it returns with another value is: the service did not store what
// was written, and the state would claim it did.
func boardOptionsCheckEcho(want map[string]string, echo *map[string]string) error {
	if echo == nil {
		return nil
	}
	var differing []string
	for key, wanted := range want {
		if stored, ok := (*echo)[key]; ok && stored != wanted {
			differing = append(differing, fmt.Sprintf("%q is %q, wanted %q", key, stored, wanted))
		}
	}
	if len(differing) == 0 {
		return nil
	}
	sort.Strings(differing)
	return fmt.Errorf("the service did not store the options as written: %s", strings.Join(differing, "; "))
}
