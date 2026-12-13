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
	servicePrincipalEntitlementPollInterval time.Duration // zero: the retry package's default
	servicePrincipalEntitlementPollTimeout  = 90 * time.Second
)

// servicePrincipalEntitlementFetch reads one entitlement for the resource. gone
// is true when the service has no such entitlement, reports it deleted, or the
// principal was deleted in its origin directory; err is any other failure.
func servicePrincipalEntitlementFetch(ctx context.Context, c *client.AggregatedClient, id uuid.UUID) (spe *memberentitlementmanagement.ServicePrincipalEntitlement, gone bool, err error) {
	got, gone, err := servicePrincipalEntitlementFetchAny(ctx, c, id)
	if err != nil || gone {
		return nil, gone, err
	}
	if got.ServicePrincipal != nil && got.ServicePrincipal.IsDeletedInOrigin != nil && *got.ServicePrincipal.IsDeletedInOrigin {
		return nil, true, nil
	}
	return got, false, nil
}

// servicePrincipalEntitlementFetchAny reads one entitlement without the
// deleted-in-origin rule: an entitlement whose principal no longer exists in its
// origin directory is returned, so the data source can report it. gone is true
// only when the service has no such entitlement or reports it deleted or none.
func servicePrincipalEntitlementFetchAny(ctx context.Context, c *client.AggregatedClient, id uuid.UUID) (spe *memberentitlementmanagement.ServicePrincipalEntitlement, gone bool, err error) {
	got, err := c.MemberEntitleManagementClient.GetServicePrincipalEntitlement(ctx,
		memberentitlementmanagement.GetServicePrincipalEntitlementArgs{ServicePrincipalId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("reading service principal entitlement: %w", err)
	}
	if got == nil || got.Id == nil || isServicePrincipalEntitlementDeleted(got) {
		return nil, true, nil
	}
	return got, false, nil
}

// isServicePrincipalEntitlementDeleted returns true when the access level
// indicates the service principal has been removed (status == Deleted or None).
func isServicePrincipalEntitlementDeleted(spe *memberentitlementmanagement.ServicePrincipalEntitlement) bool {
	if spe == nil || spe.AccessLevel == nil || spe.AccessLevel.Status == nil {
		return false
	}
	return *spe.AccessLevel.Status == accounts.AccountUserStatusValues.Deleted ||
		*spe.AccessLevel.Status == accounts.AccountUserStatusValues.None
}

// servicePrincipalEntitlementSatisfies reports whether got shows everything the
// expanded plan (want) asked for. Fields the plan left out are not checked.
func servicePrincipalEntitlementSatisfies(want, got *memberentitlementmanagement.ServicePrincipalEntitlement) bool {
	if got == nil || got.Id == nil {
		return false
	}
	if w := want.AccessLevel; w != nil {
		g := got.AccessLevel
		if g == nil {
			return false
		}
		if w.AccountLicenseType != nil && (g.AccountLicenseType == nil ||
			!servicePrincipalEntitlementLicenseTypeEquivalent(string(*w.AccountLicenseType), string(*g.AccountLicenseType))) {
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
			if !servicePrincipalEntitlementHasProject(got.ProjectEntitlements, wp) {
				return false
			}
		}
	}
	return true
}

func servicePrincipalEntitlementHasProject(have *[]memberentitlementmanagement.ProjectEntitlement, wp memberentitlementmanagement.ProjectEntitlement) bool {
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
				if !servicePrincipalEntitlementHasTeam(hp.TeamRefs, wt) {
					return false
				}
			}
		}
		return true
	}
	return false
}

func servicePrincipalEntitlementHasTeam(have *[]memberentitlementmanagement.TeamRef, wt memberentitlementmanagement.TeamRef) bool {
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

// servicePrincipalEntitlementSettle returns the entitlement a write produced.
// The write's own response is used when it already satisfies want; otherwise
// the entitlement is read until two consecutive reads do. A read error ends the
// wait; running out of time is an error that names what was still missing.
func servicePrincipalEntitlementSettle(ctx context.Context, c *client.AggregatedClient, id uuid.UUID, want, written *memberentitlementmanagement.ServicePrincipalEntitlement) (*memberentitlementmanagement.ServicePrincipalEntitlement, error) {
	if written != nil && servicePrincipalEntitlementSatisfies(want, written) {
		return written, nil
	}

	got, err := retry.UntilValue(ctx, retry.Options{
		What:     "the service principal entitlement to show the written access level and project entitlements",
		Timeout:  servicePrincipalEntitlementPollTimeout,
		Interval: servicePrincipalEntitlementPollInterval,
		Stable:   2,
	}, func(context.Context) (*memberentitlementmanagement.ServicePrincipalEntitlement, bool, error) {
		got, gone, err := servicePrincipalEntitlementFetch(ctx, c, id)
		if err != nil {
			return nil, false, err
		}
		return got, !gone && servicePrincipalEntitlementSatisfies(want, got), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("service principal entitlement %s did not show the written access level and project entitlements within %s", id, t.Timeout)
		})
	}
	return got, nil
}
