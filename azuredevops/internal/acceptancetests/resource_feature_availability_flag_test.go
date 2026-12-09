//go:build (all || resource_feature_availability_flag) && !exclude_resource_feature_availability_flag

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const (
	featureAvailabilityFlagResourceNode = "betterado_feature_availability_flag.test"

	// Opt-in variables for the tests that write for one user or at application level.
	featureAvailabilityFlagUserEmailEnv = "AZDO_TEST_FEATURE_FLAG_USER_EMAIL"
	featureAvailabilityFlagAppLevelEnv  = "AZDO_TEST_FEATURE_FLAG_APPLICATION_LEVEL"
)

func hclFeatureAvailabilityFlag(name, explicitState, extra string) string {
	return fmt.Sprintf(`
resource "betterado_feature_availability_flag" "test" {
  name           = %[1]q
  explicit_state = %[2]q
  %[3]s
}
`, name, explicitState, extra)
}

// featureAvailabilityFlagAccReadBack asserts the resource's attributes against the
// flag as the service returns it.
func featureAvailabilityFlagAccReadBack(name, email, wantExplicit string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[featureAvailabilityFlagResourceNode]
		if !ok {
			return fmt.Errorf("%s not found in state", featureAvailabilityFlagResourceNode)
		}
		flag, err := featureAvailabilityFlagAccGet(name, email)
		if err != nil {
			return fmt.Errorf("reading feature flag %q: %w", name, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-feature-availability-flag",
			fmt.Sprintf("%s/_apis/FeatureFlags/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), name), flag)
		if got := featureAvailabilityFlagAccDeref(flag.ExplicitState); got != wantExplicit {
			return fmt.Errorf("the service reports explicit state %q, want %q", got, wantExplicit)
		}
		want := map[string]string{
			"id":              name,
			"name":            name,
			"explicit_state":  wantExplicit,
			"effective_state": featureAvailabilityFlagAccDeref(flag.EffectiveState),
			"description":     featureAvailabilityFlagAccDeref(flag.Description),
		}
		for attr, v := range want {
			if got := rs.Primary.Attributes[attr]; got != v {
				return fmt.Errorf("%s: state has %q, the service returned %q", attr, got, v)
			}
		}
		return nil
	}
}

// featureAvailabilityFlagAccCheckRestored verifies, through the API, that once destroyed the flag
// is back to the explicit state it had before the resource adopted it.
func featureAvailabilityFlagAccCheckRestored(email, prior string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "betterado_feature_availability_flag" {
				continue
			}
			name := rs.Primary.Attributes["name"]
			err := testutils.EventuallyGone(func() error {
				flag, err := featureAvailabilityFlagAccGet(name, email)
				if err != nil {
					return fmt.Errorf("reading feature flag %q: %w", name, err)
				}
				if got := featureAvailabilityFlagAccDeref(flag.ExplicitState); got != prior {
					return fmt.Errorf("feature flag %q has explicit state %q after destroy, it had %q before the resource adopted it", name, got, prior)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
}

// TestAccFeatureAvailabilityFlag_basic sets a service flag's explicit state to the
// state it already evaluates to (so nothing changes for the organization), reads
// it back, imports it, updates it to Undefined and back, and checks that destroy
// puts back the explicit state the flag had before the resource adopted it.
func TestAccFeatureAvailabilityFlag_basic(t *testing.T) {
	testutils.PreCheck(t, nil)
	name, effective, prior := featureAvailabilityFlagAccPrecheckHostFlag(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             featureAvailabilityFlagAccCheckRestored("", prior),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureAvailabilityFlag(name, effective, ""),
				Check: resource.ComposeTestCheckFunc(
					featureAvailabilityFlagAccReadBack(name, "", effective),
					resource.TestCheckResourceAttr(featureAvailabilityFlagResourceNode, "effective_state", effective),
					resource.TestCheckResourceAttrSet(featureAvailabilityFlagResourceNode, "description"),
				),
			},
			{
				Config:             hclFeatureAvailabilityFlag(name, effective, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:      featureAvailabilityFlagResourceNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: hclFeatureAvailabilityFlag(name, "Undefined", ""),
				Check:  featureAvailabilityFlagAccReadBack(name, "", "Undefined"),
			},
			{
				Config: hclFeatureAvailabilityFlag(name, effective, ""),
				Check:  featureAvailabilityFlagAccReadBack(name, "", effective),
			},
		},
	})
}

// TestAccFeatureAvailabilityFlag_invalidState checks that the lowercase Feature
// Management spellings are rejected at plan time.
func TestAccFeatureAvailabilityFlag_invalidState(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclFeatureAvailabilityFlag(featureAvailabilityFlagAccName(), "enabled", ""),
				ExpectError: regexp.MustCompile(`explicit_state value must be one of`),
				PlanOnly:    true,
			},
		},
	})
}

// TestAccFeatureAvailabilityFlag_applicationLevel also sets the flag at application
// level. It writes beyond the organization, so it runs only when
// AZDO_TEST_FEATURE_FLAG_APPLICATION_LEVEL is set.
func TestAccFeatureAvailabilityFlag_applicationLevel(t *testing.T) {
	if os.Getenv(featureAvailabilityFlagAppLevelEnv) == "" {
		t.Skipf("%s not set", featureAvailabilityFlagAppLevelEnv)
	}
	testutils.PreCheck(t, nil)
	name, effective, prior := featureAvailabilityFlagAccPrecheckHostFlag(t)
	extra := "set_at_application_level_also = true"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             featureAvailabilityFlagAccCheckRestored("", prior),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureAvailabilityFlag(name, effective, extra),
				Check: resource.ComposeTestCheckFunc(
					featureAvailabilityFlagAccReadBack(name, "", effective),
					resource.TestCheckResourceAttr(featureAvailabilityFlagResourceNode, "set_at_application_level_also", "true"),
				),
			},
			{
				Config:             hclFeatureAvailabilityFlag(name, effective, extra),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeatureAvailabilityFlag(name, "Undefined", extra),
				Check:  featureAvailabilityFlagAccReadBack(name, "", "Undefined"),
			},
		},
	})
}

// TestAccFeatureAvailabilityFlag_userScoped sets a flag for one user. It runs only
// when AZDO_TEST_FEATURE_FLAG_USER_EMAIL names a real user of the organization, and
// puts that user's explicit state back to what it was.
func TestAccFeatureAvailabilityFlag_userScoped(t *testing.T) {
	email := os.Getenv(featureAvailabilityFlagUserEmailEnv)
	if email == "" {
		t.Skipf("%s not set", featureAvailabilityFlagUserEmailEnv)
	}
	featureAvailabilityFlagAccRequireWrite(t)
	testutils.PreCheck(t, nil)
	name := featureAvailabilityFlagAccName()
	prior, err := featureAvailabilityFlagAccGet(name, email)
	if err != nil {
		t.Fatalf("reading feature flag %q for the test user: %v", name, err)
	}
	priorState := featureAvailabilityFlagAccDeref(prior.ExplicitState)
	t.Cleanup(func() {
		if err := featureAvailabilityFlagAccPatch(name, email, priorState); err != nil {
			t.Errorf("restoring feature flag %q for the test user to %q: %v", name, priorState, err)
		}
	})
	first, second := "On", "Off"
	if priorState == "On" {
		first, second = "Off", "On"
	}
	extra := fmt.Sprintf("user_email = %q", email)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             featureAvailabilityFlagAccCheckRestored(email, priorState),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureAvailabilityFlag(name, first, extra),
				Check: resource.ComposeTestCheckFunc(
					featureAvailabilityFlagAccReadBack(name, email, first),
					resource.TestCheckResourceAttr(featureAvailabilityFlagResourceNode, "user_email", email),
				),
			},
			{
				Config:             hclFeatureAvailabilityFlag(name, first, extra),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclFeatureAvailabilityFlag(name, second, extra),
				Check:  featureAvailabilityFlagAccReadBack(name, email, second),
			},
		},
	})
}
