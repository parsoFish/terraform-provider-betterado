package memberentitlementmanagement

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The entitlement service acknowledges a write before every replica serves it:
// a read straight after can return the previous access level or project list.
// State is therefore built from the write's own response when that response
// already shows what was sent, and otherwise from reads polled until they do.
var (
	userEntitlementPollInterval time.Duration // zero: the retry package's default
	userEntitlementPollTimeout  = 90 * time.Second
)

// userEntitlementFetch reads one entitlement. gone is true when the service has
// no such entitlement or reports it deleted; err is any other failure.
func userEntitlementFetch(ctx context.Context, c *client.AggregatedClient, id uuid.UUID) (ue *memberentitlementmanagement.UserEntitlement, gone bool, err error) {
	return userEntitlementFetchWith(ctx, c, memberentitlementmanagement.GetUserEntitlementArgs{UserId: &id})
}

// userEntitlementFetchByDescriptor reads one entitlement by the user's graph
// descriptor, with the same meaning of gone and err as userEntitlementFetch.
func userEntitlementFetchByDescriptor(ctx context.Context, c *client.AggregatedClient, descriptor string) (ue *memberentitlementmanagement.UserEntitlement, gone bool, err error) {
	return userEntitlementFetchWith(ctx, c, memberentitlementmanagement.GetUserEntitlementArgs{UserDescriptor: &descriptor})
}

func userEntitlementFetchWith(ctx context.Context, c *client.AggregatedClient, args memberentitlementmanagement.GetUserEntitlementArgs) (ue *memberentitlementmanagement.UserEntitlement, gone bool, err error) {
	got, err := c.MemberEntitleManagementClient.GetUserEntitlement(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("reading user entitlement: %w", err)
	}
	if got == nil || got.Id == nil || isUserDeletedFramework(got) {
		return nil, true, nil
	}
	return got, false, nil
}

// isUserDeletedFramework returns true when the access level indicates the user
// has been removed (status == Deleted or None).
func isUserDeletedFramework(userEntitlement *memberentitlementmanagement.UserEntitlement) bool {
	if userEntitlement == nil {
		return true
	}
	if userEntitlement.AccessLevel == nil || userEntitlement.AccessLevel.Status == nil {
		return false
	}
	return *userEntitlement.AccessLevel.Status == accounts.AccountUserStatusValues.Deleted ||
		*userEntitlement.AccessLevel.Status == accounts.AccountUserStatusValues.None
}

// userEntitlementSatisfies reports whether got shows everything the expanded
// plan (want) asked for. Fields the plan left out are not checked.
func userEntitlementSatisfies(want, got *memberentitlementmanagement.UserEntitlement) bool {
	if got == nil || got.Id == nil {
		return false
	}
	if w := want.AccessLevel; w != nil {
		g := got.AccessLevel
		if g == nil {
			return false
		}
		if w.AccountLicenseType != nil && (g.AccountLicenseType == nil ||
			!userEntitlementLicenseTypeEquivalent(string(*w.AccountLicenseType), string(*g.AccountLicenseType))) {
			return false
		}
		if w.LicensingSource != nil && (g.LicensingSource == nil ||
			!strings.EqualFold(string(*w.LicensingSource), string(*g.LicensingSource))) {
			return false
		}
		if w.MsdnLicenseType != nil && (g.MsdnLicenseType == nil ||
			!strings.EqualFold(string(*w.MsdnLicenseType), string(*g.MsdnLicenseType))) {
			return false
		}
	}
	if want.ProjectEntitlements != nil {
		for _, wp := range *want.ProjectEntitlements {
			if !userEntitlementHasProject(got.ProjectEntitlements, wp) {
				return false
			}
		}
	}
	return true
}

func userEntitlementHasProject(have *[]memberentitlementmanagement.ProjectEntitlement, wp memberentitlementmanagement.ProjectEntitlement) bool {
	if have == nil || wp.ProjectRef == nil || wp.ProjectRef.Id == nil {
		return false
	}
	for _, hp := range *have {
		if hp.ProjectRef == nil || hp.ProjectRef.Id == nil || *hp.ProjectRef.Id != *wp.ProjectRef.Id {
			continue
		}
		if wp.Group != nil && wp.Group.GroupType != nil &&
			(hp.Group == nil || hp.Group.GroupType == nil || !strings.EqualFold(string(*wp.Group.GroupType), string(*hp.Group.GroupType))) {
			return false
		}
		if wp.TeamRefs != nil {
			for _, wt := range *wp.TeamRefs {
				if !userEntitlementHasTeam(hp.TeamRefs, wt) {
					return false
				}
			}
		}
		return true
	}
	return false
}

func userEntitlementHasTeam(have *[]memberentitlementmanagement.TeamRef, wt memberentitlementmanagement.TeamRef) bool {
	if have == nil || wt.Id == nil {
		return false
	}
	for _, ht := range *have {
		if ht.Id != nil && *ht.Id == *wt.Id {
			return true
		}
	}
	return false
}

// userEntitlementSettle returns the entitlement a write produced.
// The write's own response is used when it already satisfies want; otherwise
// the entitlement is read until two consecutive reads do. A read error ends the
// wait; running out of time is an error that names what was still missing.
func userEntitlementSettle(ctx context.Context, c *client.AggregatedClient, id uuid.UUID, want, written *memberentitlementmanagement.UserEntitlement) (*memberentitlementmanagement.UserEntitlement, error) {
	if written != nil && userEntitlementSatisfies(want, written) {
		return written, nil
	}

	got, err := retry.UntilValue(ctx, retry.Options{
		What:     "the user entitlement to show the written access level and project entitlements",
		Timeout:  userEntitlementPollTimeout,
		Interval: userEntitlementPollInterval,
		Stable:   2,
	}, func(context.Context) (*memberentitlementmanagement.UserEntitlement, bool, error) {
		got, gone, err := userEntitlementFetch(ctx, c, id)
		if err != nil {
			return nil, false, err
		}
		return got, !gone && userEntitlementSatisfies(want, got), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("user entitlement %s did not show the written access level and project entitlements within %s", id, t.Timeout)
		})
	}
	return got, nil
}
