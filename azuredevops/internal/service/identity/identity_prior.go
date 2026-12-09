package identity

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// identityPriorKey is the private-state key of what the identity carried before
// Terraform first wrote its settings.
const identityPriorKey = "prior_settings"

// errIdentityGone says the identity is no longer served: its settings went with it.
var errIdentityGone = errors.New("the identity is not served")

// identityPrior is what an identity carried for the settings the resource
// manages when it adopted them: the custom display name (nil while the resource
// does not manage it) and what the identity held for the managed property names.
type identityPrior struct {
	DisplayName *string      `json:"display_name,omitempty"`
	Properties  adoption.Bag `json:"properties,omitempty"`
}

func identityCustomName(rec *identity.Identity) string {
	if rec.CustomDisplayName == nil {
		return ""
	}
	return *rec.CustomDisplayName
}

// identityPriorOf records the identity as served now for the names managed. The
// display name is recorded only when manageName says the resource manages it.
func identityPriorOf(rec *identity.Identity, managed []string, manageName bool) (identityPrior, error) {
	all, err := identityRecordPropertiesToMap(rec.Properties)
	if err != nil {
		return identityPrior{}, err
	}
	prior := identityPrior{Properties: adoption.BagOf(managed, all)}
	if manageName {
		name := identityCustomName(rec)
		prior.DisplayName = &name
	}
	return prior, nil
}

// identityAdoptHooks are the points of apply where the resource saves what
// would be lost if a later step failed. Both are optional.
type identityAdoptHooks struct {
	// read runs once the identity is read, before anything is written.
	read func(existing *identity.Identity, managed []string, settings identitySettings) diag.Diagnostics
	// written runs as soon as the service accepted the write, before the wait that can fail.
	written func()
}

// recordPrior is the Create hook: it records what the identity carries.
func (r *identityResource) recordPrior(ctx context.Context, store adoption.Store, manageName bool) func(*identity.Identity, []string, identitySettings) diag.Diagnostics {
	return func(existing *identity.Identity, managed []string, _ identitySettings) diag.Diagnostics {
		var diags diag.Diagnostics
		prior, err := identityPriorOf(existing, managed, manageName)
		if err != nil {
			diags.AddError("Recording the existing identity settings", err.Error())
			return diags
		}
		diags.Append(adoption.Record(ctx, store, identityPriorKey, prior)...)
		return diags
	}
}

// extendPrior is the Update hook: names the configuration manages now (a
// property, or the display name) are adopted like the first ones. Without a
// record (an imported resource) nothing is recorded.
func (r *identityResource) extendPrior(ctx context.Context, store adoption.Store) func(*identity.Identity, []string, identitySettings) diag.Diagnostics {
	return func(existing *identity.Identity, managed []string, settings identitySettings) diag.Diagnostics {
		recorded, found, diags := adoption.Recorded[identityPrior](ctx, store, identityPriorKey)
		if diags.HasError() || !found {
			return diags
		}
		all, err := identityRecordPropertiesToMap(existing.Properties)
		if err != nil {
			diags.AddError("Recording the existing identity settings", err.Error())
			return diags
		}
		next := identityPrior{DisplayName: recorded.DisplayName, Properties: recorded.Properties.Extend(managed, all)}
		if next.DisplayName == nil && settings.customDisplayName != nil {
			name := identityCustomName(existing)
			next.DisplayName = &name
		}
		diags.Append(adoption.Record(ctx, store, identityPriorKey, next)...)
		return diags
	}
}

// restorePrior puts the identity's settings back to what it carried when the
// resource adopted them: the recorded display name, the recorded value of every
// managed property that existed, and no value for the ones that did not; the
// read-back confirms them. A resource without a record (an imported one)
// leaves the identity as it is.
func (r *identityResource) restorePrior(ctx context.Context, store adoption.Store, id uuid.UUID, managed []string, allowMetadataUpdate *bool) diag.Diagnostics {
	return adoption.Restore(ctx, store, adoption.Plan[identityPrior]{
		What: fmt.Sprintf("settings of identity %s", id),
		Key:  identityPriorKey,
		Put: func(ctx context.Context, want identityPrior) error {
			rec, err := identityReadSettings(ctx, r.client, id, []string{identityRecordAllProps})
			if err != nil {
				return err
			}
			if rec == nil {
				return errIdentityGone
			}
			existing, absent := want.Properties.Restorable(managed)
			now, err := identityRecordPropertiesToMap(rec.Properties)
			if err != nil {
				return err
			}
			settings := identitySettings{customDisplayName: want.DisplayName, set: existing, allowMetadataUpdate: allowMetadataUpdate}
			for _, name := range absent {
				if value, there := now[name]; there && value != "" {
					settings.clear = append(settings.clear, name)
				}
			}
			if settings.empty() {
				return nil
			}
			return identityWriteSettings(ctx, r.client, id, rec, settings)
		},
		Get: func(ctx context.Context) (identityPrior, error) {
			rec, err := identityReadSettings(ctx, r.client, id, managed)
			if err != nil {
				return identityPrior{}, err
			}
			if rec == nil {
				return identityPrior{}, errIdentityGone
			}
			return identityPriorOf(rec, managed, true)
		},
		Matches: func(want, got identityPrior) bool {
			if want.DisplayName != nil && (got.DisplayName == nil || *want.DisplayName != *got.DisplayName) {
				return false
			}
			return want.Properties.Same(got.Properties, managed)
		},
		Gone:     func(err error) bool { return errors.Is(err, errIdentityGone) || utils.ResponseWasNotFound(err) },
		Timeout:  identitySettingsPollTimeout,
		Interval: identitySettingsPollInterval,
	})
}
