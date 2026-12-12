package featuremanagement

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The service reports and accepts feature availability states as capitalised
// strings, unlike the lowercase states of Feature Management.
const (
	featureAvailabilityStateOn        = "On"
	featureAvailabilityStateOff       = "Off"
	featureAvailabilityStateUndefined = "Undefined"
)

// Bounds for waiting until a read reflects a write (the service is eventually
// consistent after a PATCH).
const (
	featureAvailabilityFlagSettleTimeout  = 60 * time.Second
	featureAvailabilityFlagSettleInterval = 2 * time.Second
)

// featureAvailabilityFlagStates lists the explicit states the API accepts.
func featureAvailabilityFlagStates() []string {
	return []string{featureAvailabilityStateOn, featureAvailabilityStateOff, featureAvailabilityStateUndefined}
}

// featureAvailabilityFlagStateValidator rejects every explicit state the API
// does not know, including the lowercase Feature Management spellings.
func featureAvailabilityFlagStateValidator() validator.String {
	return stringvalidator.OneOf(featureAvailabilityFlagStates()...)
}

// featureAvailabilityFlagView is the provider's view of one FeatureFlag.
type featureAvailabilityFlagView struct {
	Name           string
	Description    string
	EffectiveState string
	ExplicitState  string
}

// featureAvailabilityFlagFromAPI flattens an API flag. It is an error for the
// API to answer without a flag.
func featureAvailabilityFlagFromAPI(flag *featureavailabilityapi.FeatureFlag) (featureAvailabilityFlagView, error) {
	if flag == nil {
		return featureAvailabilityFlagView{}, fmt.Errorf("the service returned no feature flag")
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return featureAvailabilityFlagView{
		Name:           str(flag.Name),
		Description:    str(flag.Description),
		EffectiveState: str(flag.EffectiveState),
		ExplicitState:  str(flag.ExplicitState),
	}, nil
}

// featureAvailabilityFlagLookup identifies a flag and, optionally, the user
// whose view of it is read or written.
type featureAvailabilityFlagLookup struct {
	Name      string
	UserEmail string
	UserID    string
}

// featureAvailabilityFlagGet reads a flag by name, for a user when one is given.
func featureAvailabilityFlagGet(ctx context.Context, c featureavailabilityapi.Client, lookup featureAvailabilityFlagLookup) (*featureavailabilityapi.FeatureFlag, error) {
	name := lookup.Name
	switch {
	case lookup.UserEmail != "":
		return c.GetFeatureFlagByNameAndUserEmail(ctx, featureavailabilityapi.GetFeatureFlagByNameAndUserEmailArgs{
			Name:      &name,
			UserEmail: &lookup.UserEmail,
		})
	case lookup.UserID != "":
		id, err := uuid.Parse(lookup.UserID)
		if err != nil {
			return nil, fmt.Errorf("user id %q is not a UUID: %w", lookup.UserID, err)
		}
		return c.GetFeatureFlagByNameAndUserId(ctx, featureavailabilityapi.GetFeatureFlagByNameAndUserIdArgs{
			Name:   &name,
			UserId: &id,
		})
	default:
		return c.GetFeatureFlagByName(ctx, featureavailabilityapi.GetFeatureFlagByNameArgs{Name: &name})
	}
}

// featureAvailabilityFlagSettle returns the flag as it reads after a write of
// wantState. It trusts the write's own response when that already shows the
// state; otherwise it polls the read, bounded by timeout and ctx, until the
// read reflects the write, and fails with a clear error on timeout.
func featureAvailabilityFlagSettle(
	ctx context.Context,
	c featureavailabilityapi.Client,
	lookup featureAvailabilityFlagLookup,
	written *featureavailabilityapi.FeatureFlag,
	wantState string,
	timeout, interval time.Duration,
) (featureAvailabilityFlagView, error) {
	if written != nil && written.ExplicitState != nil && strings.EqualFold(*written.ExplicitState, wantState) {
		return featureAvailabilityFlagFromAPI(written)
	}

	var last string
	view, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("feature flag %q to read %q", lookup.Name, wantState),
		Timeout:  timeout,
		Interval: interval,
	}, func(ctx context.Context) (featureAvailabilityFlagView, bool, error) {
		flag, err := featureAvailabilityFlagGet(ctx, c, lookup)
		if err != nil {
			return featureAvailabilityFlagView{}, false, fmt.Errorf("reading feature flag %q after writing it: %w", lookup.Name, err)
		}
		view, err := featureAvailabilityFlagFromAPI(flag)
		if err != nil {
			return featureAvailabilityFlagView{}, false, err
		}
		last = view.ExplicitState
		return view, strings.EqualFold(view.ExplicitState, wantState), nil
	})
	if err != nil {
		if retry.IsTimeout(err) && !retry.ContextEnded(err) {
			return featureAvailabilityFlagView{}, retry.Describe(err, func(t *retry.TimeoutError) string {
				return fmt.Sprintf("feature flag %q still reads explicit state %q %s after being set to %q", lookup.Name, last, t.Timeout, wantState)
			})
		}
		return featureAvailabilityFlagView{}, err
	}
	return view, nil
}
