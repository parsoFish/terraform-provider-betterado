//go:build all

package acceptancetests

import (
	"context"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccProjectPoolRelease is a recovery entry point, not a test of the provider: with
// AZDO_TEST_PROJECT_POOL_RELEASE_TAG=<tag> it returns every live project that carries
// that run tag's fixture name to the standing range of the project pool by rename. A
// test process that died leaves its leased project under that name. It deletes nothing.
func TestAccProjectPoolRelease(t *testing.T) {
	tag := testutils.ProjectPoolReleaseRequested()
	if tag == "" {
		t.Skipf("recovery: %s not set", testutils.ProjectPoolReleaseTagEnvVar)
	}
	testutils.PreCheck(t, nil)
	if _, err := testutils.ReleaseTaggedProjects(context.Background(), t.Logf, tag); err != nil {
		t.Fatalf("releasing the projects of tag %s: %v", tag, err)
	}
}

// TestAccProjectPoolStatus logs the standing range of the project pool in counts only
// (standing free, leased, soft-deleted fixtures, the configured size) when
// AZDO_TEST_PROJECT_POOL_STATUS=1. It changes nothing.
func TestAccProjectPoolStatus(t *testing.T) {
	if !testutils.ProjectPoolStatusRequested() {
		t.Skipf("status: %s not set to 1", testutils.ProjectPoolStatusEnvVar)
	}
	testutils.PreCheck(t, nil)
	if err := testutils.ProjectPoolStatus(context.Background(), t.Logf); err != nil {
		t.Fatalf("project pool status: %v", err)
	}
}
