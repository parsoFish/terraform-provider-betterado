//go:build all

package acceptancetests

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	projectPoolProbeTrialsPerStrategy = 8
	// projectPoolProbeBudget stops new trials early enough for the last one to finish
	// inside the wrapper's time limit.
	projectPoolProbeBudget  = 38 * time.Minute
	projectPoolProbeTimeout = 43 * time.Minute
	// The concurrent mode runs its three conditions one after another and may serialise
	// every trial of the last two.
	projectPoolProbeConcurrentBudget  = 55 * time.Minute
	projectPoolProbeConcurrentTimeout = 65 * time.Minute
)

// TestAccProjectPoolProbe is a diagnostic, not a test of the provider: it measures
// which restore sequence lets a restored fixture's default team be renamed (see
// testutils.RunProjectPoolProbe). It runs only when AZDO_TEST_PROJECT_POOL_PROBE is set,
// restores soft-deleted fixtures and soft-deletes each of them again before it ends.
// With AZDO_TEST_PROJECT_POOL_PROBE_MODE=concurrent it runs workers side by side
// under three coordination conditions instead (testutils.RunProjectPoolConcurrentProbe).
func TestAccProjectPoolProbe(t *testing.T) {
	if os.Getenv(testutils.ProjectPoolProbeEnvVar) == "" {
		t.Skipf("diagnostic: %s not set", testutils.ProjectPoolProbeEnvVar)
	}
	testutils.PreCheck(t, nil)

	if os.Getenv(testutils.ProjectPoolProbeModeEnvVar) == testutils.ProjectPoolProbeModeConcurrent {
		ctx, cancel := context.WithTimeout(context.Background(), projectPoolProbeConcurrentTimeout)
		defer cancel()
		if _, err := testutils.RunProjectPoolConcurrentProbe(ctx, t.Logf, projectPoolProbeConcurrentBudget); err != nil {
			t.Fatalf("project pool concurrent probe: %v", err)
		}
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), projectPoolProbeTimeout)
	defer cancel()
	if _, err := testutils.RunProjectPoolProbe(ctx, t.Logf, projectPoolProbeTrialsPerStrategy, projectPoolProbeBudget); err != nil {
		t.Fatalf("project pool probe: %v", err)
	}
}
