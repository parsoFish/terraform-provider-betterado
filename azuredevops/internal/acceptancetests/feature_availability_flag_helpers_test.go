//go:build all || resource_feature_availability_flag || data_feature_availability_flag

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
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
	// featureAvailabilityFlagWriteEnv opts in to the tests that write a flag: the
	// service refuses them unless the token's owner holds "Edit Feature Flags" on
	// AccountScopedFeatureAvailabilityPrivileges.
	featureAvailabilityFlagWriteEnv = "AZDO_TEST_FEATURE_FLAG_WRITE"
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
		return clients.FeatureAvailabilityClient.GetFeatureFlagByNameAndUserEmail(context.Background(),
			featureavailabilityapi.GetFeatureFlagByNameAndUserEmailArgs{Name: converter.String(name), UserEmail: converter.String(email)})
	}
	return clients.FeatureAvailabilityClient.GetFeatureFlagByName(context.Background(),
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
	_, err = clients.FeatureAvailabilityClient.UpdateFeatureFlag(context.Background(), args)
	return err
}

// featureAvailabilityFlagAccRequireWrite skips a test that writes a flag unless the
// operator says the token may.
func featureAvailabilityFlagAccRequireWrite(t *testing.T) {
	t.Helper()
	if os.Getenv(featureAvailabilityFlagWriteEnv) == "" {
		t.Skipf("%s not set: writing a feature flag needs the Edit Feature Flags permission", featureAvailabilityFlagWriteEnv)
	}
}

// featureAvailabilityFlagAccPrecheckHostFlag loads the flag the tests use and skips the test when
// the flag is missing. It returns the state the flag currently evaluates to and the explicit state
// it has now: the one destroy must put back, which the test also restores when it ends as a
// safety net.
func featureAvailabilityFlagAccPrecheckHostFlag(t *testing.T) (name, effective, prior string) {
	t.Helper()
	featureAvailabilityFlagAccRequireWrite(t)
	name = featureAvailabilityFlagAccName()
	flag, err := featureAvailabilityFlagAccGet(name, "")
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			t.Skipf("feature flag %q does not exist on this organization", name)
		}
		t.Fatalf("reading feature flag %q: %v", name, err)
	}
	if flag.EffectiveState == nil || (*flag.EffectiveState != "On" && *flag.EffectiveState != "Off") {
		t.Skipf("feature flag %q has no On/Off effective state to keep", name)
	}
	prior = featureAvailabilityFlagAccDeref(flag.ExplicitState)
	if prior == "" {
		prior = "Undefined"
	}
	t.Cleanup(func() {
		if now, getErr := featureAvailabilityFlagAccGet(name, ""); getErr == nil && featureAvailabilityFlagAccDeref(now.ExplicitState) == prior {
			return
		}
		if err := featureAvailabilityFlagAccPatch(name, "", prior); err != nil {
			t.Errorf("restoring feature flag %q to %q: %v", name, prior, err)
		}
	})
	return name, *flag.EffectiveState, prior
}

// featureAvailabilityFlagAccIdentity returns the identity id and sign-in address of
// the account the tests run as, from the organization's connection data (a GET), and
// skips the test when they cannot be resolved.
func featureAvailabilityFlagAccIdentity(t *testing.T) (id, email string) {
	t.Helper()
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	req, err := http.NewRequest(http.MethodGet, orgURL+"/_apis/connectionData?api-version=7.1-preview", nil)
	if err != nil {
		t.Fatalf("building the connection data request: %v", err)
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Skipf("cannot resolve the identity the tests run as: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Skipf("cannot resolve the identity the tests run as: connection data returned %s", resp.Status)
	}
	var data struct {
		AuthenticatedUser struct {
			ID         string `json:"id"`
			Properties struct {
				Account struct {
					Value string `json:"$value"`
				} `json:"Account"`
			} `json:"properties"`
		} `json:"authenticatedUser"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		t.Skipf("cannot decode the connection data: %v", err)
	}
	if _, err := uuid.Parse(data.AuthenticatedUser.ID); err != nil {
		t.Skipf("the connection data carries no identity id: %v", err)
	}
	return data.AuthenticatedUser.ID, data.AuthenticatedUser.Properties.Account.Value
}
