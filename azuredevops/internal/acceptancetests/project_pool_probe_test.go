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
)

// TestAccProjectPoolProbe is a diagnostic, not a test of the provider: it measures
// which restore sequence lets a restored fixture's default team be renamed (see
// testutils.RunProjectPoolProbe). It runs only when AZDO_TEST_PROJECT_POOL_PROBE is set,
// restores soft-deleted fixtures and soft-deletes each of them again before it ends.
func TestAccProjectPoolProbe(t *testing.T) {
	if os.Getenv(testutils.ProjectPoolProbeEnvVar) == "" {
		t.Skipf("diagnostic: %s not set", testutils.ProjectPoolProbeEnvVar)
	}
	testutils.PreCheck(t, nil)

	ctx, cancel := context.WithTimeout(context.Background(), projectPoolProbeTimeout)
	defer cancel()
	if _, err := testutils.RunProjectPoolProbe(ctx, t.Logf, projectPoolProbeTrialsPerStrategy, projectPoolProbeBudget); err != nil {
		t.Fatalf("project pool probe: %v", err)
	}
}
