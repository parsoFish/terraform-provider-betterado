//go:build all || resource_feature_availability_flag || data_feature_availability_flag

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/profile"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// featureAvailabilityFlagDefaultName is a long-lived Microsoft service flag whose
	// explicit state is Undefined on a stock organization; the tests only ever write
	// the state it already evaluates to, and put it back to Undefined.
	featureAvailabilityFlagDefaultName = "Packaging.Feed.NewArtifactsWeb"
	// featureAvailabilityFlagNameEnv overrides the flag the tests use.
	featureAvailabilityFlagNameEnv = "AZDO_TEST_FEATURE_FLAG_NAME"
)

func featureAvailabilityFlagAccName() string {
	if v := strings.TrimSpace(os.Getenv(featureAvailabilityFlagNameEnv)); v != "" {
		return v
	}
	return featureAvailabilityFlagDefaultName
}

// featureAvailabilityFlagAccGet reads a flag straight from the service, for a
// user when email is not empty.
func featureAvailabilityFlagAccGet(name, email string) (*featureavailabilityapi.FeatureFlag, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building the Azure DevOps client: %w", err)
	}
	if email != "" {
		return clients.FeatureAvailabilityClient.GetFeatureFlagByNameAndUserEmail(clients.Ctx,
			featureavailabilityapi.GetFeatureFlagByNameAndUserEmailArgs{Name: converter.String(name), UserEmail: converter.String(email)})
	}
	return clients.FeatureAvailabilityClient.GetFeatureFlagByName(clients.Ctx,
		featureavailabilityapi.GetFeatureFlagByNameArgs{Name: converter.String(name)})
}

// featureAvailabilityFlagAccPatch writes a flag's explicit state straight to the service.
func featureAvailabilityFlagAccPatch(name, email, state string) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the Azure DevOps client: %w", err)
	}
	args := featureavailabilityapi.UpdateFeatureFlagArgs{
		Name:  converter.String(name),
		State: &featureavailabilityapi.FeatureFlagPatch{State: converter.String(state)},
	}
	if email != "" {
		args.UserEmail = converter.String(email)
	}
	_, err = clients.FeatureAvailabilityClient.UpdateFeatureFlag(clients.Ctx, args)
	return err
}

// featureAvailabilityFlagAccPrecheckHostFlag loads the flag the tests use and skips
// the test when the flag is missing or already carries an explicit state: the test
// could not put it back to what it was by destroying its own resource. It returns
// the state the flag currently evaluates to.
func featureAvailabilityFlagAccPrecheckHostFlag(t *testing.T) (name, effective string) {
	t.Helper()
	name = featureAvailabilityFlagAccName()
	flag, err := featureAvailabilityFlagAccGet(name, "")
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			t.Skipf("feature flag %q does not exist on this organization", name)
		}
		t.Fatalf("reading feature flag %q: %v", name, err)
	}
	if flag.ExplicitState == nil || *flag.ExplicitState != "Undefined" {
		t.Skipf("feature flag %q already has an explicit state; the test can only restore a flag that starts Undefined", name)
	}
	if flag.EffectiveState == nil || (*flag.EffectiveState != "On" && *flag.EffectiveState != "Off") {
		t.Skipf("feature flag %q has no On/Off effective state to keep", name)
	}
	return name, *flag.EffectiveState
}

// featureAvailabilityFlagAccIdentity returns the identity id and e-mail address of
// the account the tests run as (read only), skipping when they cannot be resolved.
func featureAvailabilityFlagAccIdentity(t *testing.T) (id, email string) {
	t.Helper()
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("building the Azure DevOps client: %v", err)
	}
	me := "me"
	details := true
	p, err := clients.ProfileClient.GetProfile(clients.Ctx, profile.GetProfileArgs{Id: &me, Details: &details, CoreAttributes: converter.String("Email")})
	if err != nil || p == nil || p.Id == nil || *p.Id == uuid.Nil {
		t.Skipf("cannot resolve the identity the tests run as: %v", err)
	}
	if p.CoreAttributes != nil {
		if attr, ok := (*p.CoreAttributes)["Email"]; ok {
			if s, ok := attr.Value.(string); ok {
				email = s
			}
		}
	}
	return p.Id.String(), email
}
