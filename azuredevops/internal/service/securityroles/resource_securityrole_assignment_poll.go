package securityroles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
)

const (
	// accessInherited is the Access value of an assignment that the identity
	// holds only through a parent scope, not through an explicit assignment.
	accessInherited = "inherited"

	// defaultAssignmentTimeout bounds each poll for the eventually consistent
	// security roles API; the `timeouts` block overrides it per operation.
	defaultAssignmentTimeout = 10 * time.Minute
)

// sraPollInterval is the wait between polls (a variable so unit tests can
// shorten it).
var sraPollInterval time.Duration // zero: the retry package's default

// sraStableReads is how many consecutive polls must agree before a change is
// taken as settled. The list endpoint is eventually consistent and a stale
// replica can briefly answer with the old state right after a fresh one, so a
// single matching read is not proof.
const sraStableReads = 2

// isPermanentPollError reports whether an API error cannot be cured by waiting
// (bad request, authentication or authorisation failure) and so must end the
// poll at once instead of running it to the timeout.
func isPermanentPollError(err error) bool {
	return utils.ResponseWasStatusCode(err, http.StatusBadRequest) ||
		utils.ResponseWasStatusCode(err, http.StatusUnauthorized) ||
		utils.ResponseWasStatusCode(err, http.StatusForbidden)
}

// isAssignmentNotFound reports whether the client found no assignment for the
// identity: either the client's not-found sentinel or a 404 from the API.
func isAssignmentNotFound(err error) bool {
	return errors.Is(err, sdkroles.ErrAssignmentNotFound) || utils.ResponseWasNotFound(err)
}

// isAssignmentGone reports whether the API returned no assignment for the
// identity.
func isAssignmentGone(a *sdkroles.SecurityRoleAssignment) bool {
	return a == nil || (a.Identity == nil && a.Role == nil)
}

// isInheritedAccess reports whether the identity holds the role only by
// inheritance, i.e. no explicit assignment exists.
func isInheritedAccess(a *sdkroles.SecurityRoleAssignment) bool {
	return a != nil && a.Access != nil && strings.EqualFold(*a.Access, accessInherited)
}

// pollStable calls check until it reports done sraStableReads times in a row,
// the timeout passes or ctx is cancelled. check returns an error for a failure
// that waiting cannot cure (see isPermanentPollError); that error ends the poll at
// once. Any other error is the API still catching up and is polled through.
func pollStable(ctx context.Context, timeout time.Duration, check func(ctx context.Context) (bool, error)) error {
	err := retry.Until(ctx, retry.Options{
		What:      "the security role assignment to settle",
		Timeout:   timeout,
		Interval:  sraPollInterval,
		Stable:    sraStableReads,
		Retryable: func(err error) bool { return !isPermanentPollError(err) },
	}, check)
	var timedOut *retry.TimeoutError
	if errors.As(err, &timedOut) {
		described := retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("timed out after %s waiting for %s", t.Timeout, t.What)
		})
		return withLastError(described, timedOut.LastError)
	}
	if err != nil && ctx.Err() == nil {
		return fmt.Errorf("poll GetSecurityRoleAssignment: %w", err)
	}
	return err
}

// waitForAssignment polls the API until the explicit assignment reports the
// expected role (or until timeout) and returns the assignment it last saw. A
// permanent API error or a cancelled context ends the wait at once.
func (r *securityRoleAssignmentFrameworkResource) waitForAssignment(
	ctx context.Context,
	scope, resourceID string,
	identityID uuid.UUID,
	roleName string,
	timeout time.Duration,
) (*sdkroles.SecurityRoleAssignment, error) {
	var seen *sdkroles.SecurityRoleAssignment
	err := pollStable(ctx, timeout, func(ctx context.Context) (bool, error) {
		assignment, err := r.client.SecurityRolesClient.GetSecurityRoleAssignment(ctx, &sdkroles.GetSecurityRoleAssignmentArgs{
			Scope:      &scope,
			ResourceId: &resourceID,
			IdentityId: &identityID,
		})
		if err != nil {
			return false, err
		}
		if assignmentMatches(assignment, identityID, roleName) {
			seen = assignment
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		return nil, fmt.Errorf("waiting for security role assignment to reflect role %q: %w", roleName, err)
	}
	return seen, nil
}

// assignmentMatches reports whether the assignment is the explicit assignment
// of the expected role to the identity. Role.Scope is not compared: the API
// reports the role definition's own scope, which for a per-object assignment
// (a service connection, say) is the project-level scope, not the query scope.
func assignmentMatches(a *sdkroles.SecurityRoleAssignment, identityID uuid.UUID, roleName string) bool {
	if isAssignmentGone(a) || isInheritedAccess(a) {
		return false
	}
	if a.Identity == nil || a.Identity.ID == nil || !strings.EqualFold(*a.Identity.ID, identityID.String()) {
		return false
	}
	return a.Role != nil && a.Role.Name != nil && strings.EqualFold(*a.Role.Name, roleName)
}

// waitForDeletion polls the API until the explicit assignment for the given
// identity is gone (or until timeout). This handles ADO's eventual-consistency
// window after a PATCH revert-to-inherited request.
//
// ADO security roles distinguish "assigned" (explicit) from "inherited" access.
// The PATCH delete reverts an explicit assignment to inherited; if the identity
// has no inherited role the entry disappears entirely. Either outcome, no
// matching entry or an entry with Access="inherited", means the explicit
// Terraform-managed assignment has been removed.
func (r *securityRoleAssignmentFrameworkResource) waitForDeletion(
	ctx context.Context,
	scope, resourceID string,
	identityID uuid.UUID,
	timeout time.Duration,
) error {
	err := pollStable(ctx, timeout, func(ctx context.Context) (bool, error) {
		assignment, err := r.client.SecurityRolesClient.GetSecurityRoleAssignment(ctx, &sdkroles.GetSecurityRoleAssignmentArgs{
			Scope:      &scope,
			ResourceId: &resourceID,
			IdentityId: &identityID,
		})
		if err != nil {
			if isAssignmentNotFound(err) {
				return true, nil
			}
			return false, err
		}
		return isAssignmentGone(assignment) || isInheritedAccess(assignment), nil
	})
	if err != nil {
		return fmt.Errorf("waiting for security role assignment to be deleted (scope=%s resource_id=%s identity_id=%s): %w",
			scope, resourceID, identityID.String(), err)
	}
	return nil
}

// withLastError appends the last transient error a poll saw to its outcome, so
// a timeout names what the API kept answering.
func withLastError(err, last error) error {
	if err == nil || last == nil {
		return err
	}
	return fmt.Errorf("%w (last transient error: %v)", err, last)
}
