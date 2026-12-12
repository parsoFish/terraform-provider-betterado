package permissions

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// errWitProcessPermissionsProcessGone reports that the process the permissions belong to no longer exists.
var errWitProcessPermissionsProcessGone = errors.New("the process no longer exists")

// witProcessPermissionsTokenRegex matches an ACL token of the process namespace:
// "$PROCESS:<process id>:" for a system process, "$PROCESS:<parent id>:<process id>:"
// for one that inherits from another.
var witProcessPermissionsTokenRegex = regexp.MustCompile(
	`^\$PROCESS:(?:[0-9a-fA-F-]{36}:)?([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}):$`,
)

// witProcessPermissionsToken builds the ACL token of a process.
func witProcessPermissionsToken(processID uuid.UUID, parentID *uuid.UUID) string {
	if parentID != nil && *parentID != uuid.Nil {
		return fmt.Sprintf("$PROCESS:%s:%s:", parentID.String(), processID.String())
	}
	return fmt.Sprintf("$PROCESS:%s:", processID.String())
}

// parseWitProcessPermissionsID splits "<acl token>/<principal>" at the last slash and
// returns the token, the principal and the id of the process the token belongs to.
func parseWitProcessPermissionsID(id string) (token, principal, processID string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", "", fmt.Errorf("expected an ID of the form <acl token>/<principal descriptor>, got %q", id)
	}
	token, principal = id[:i], id[i+1:]
	m := witProcessPermissionsTokenRegex.FindStringSubmatch(token)
	if m == nil {
		return "", "", "", fmt.Errorf("%q is not a process ACL token ($PROCESS:<process id>: or $PROCESS:<parent id>:<process id>:)", token)
	}
	return token, principal, strings.ToLower(m[1]), nil
}

// newWitProcessPermissionsNamespace builds the process security namespace for a process.
// The ACL token is derived from the process (a custom process inherits from a parent), so
// the process is read; a process that does not exist yields errWitProcessPermissionsProcessGone.
func newWitProcessPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, processIDStr string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		securityhelper.SecurityNamespaceIDValues.Process,
		func(clients *client.AggregatedClient) (string, error) {
			processID, err := uuid.Parse(processIDStr)
			if err != nil {
				return "", fmt.Errorf("failed to parse process_id %q as UUID: %w", processIDStr, err)
			}
			process, err := clients.WorkItemTrackingProcessClient.GetProcessByItsId(ctx, workitemtrackingprocess.GetProcessByItsIdArgs{
				ProcessTypeId: &processID,
			})
			if utils.ResponseWasNotFound(err) {
				return "", errWitProcessPermissionsProcessGone
			}
			if err != nil {
				return "", fmt.Errorf("failed to get process: %w", err)
			}
			return witProcessPermissionsToken(processID, process.ParentProcessTypeId), nil
		},
	)
}
