//go:build (all || data_feature_availability_flag) && !exclude_data_feature_availability_flag

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const featureAvailabilityFlagDataNode = "data.betterado_feature_availability_flag.test"

func hclFeatureAvailabilityFlagData(name string, extra string) string {
	return fmt.Sprintf(`
data "betterado_feature_availability_flag" "test" {
  name = %[1]q
  %[2]s
}
`, name, extra)
}

// featureAvailabilityFlagDataChecks asserts every computed attribute against the
// flag as the service returns it for the same lookup.
func featureAvailabilityFlagDataChecks(name, email string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[featureAvailabilityFlagDataNode]
		if !ok {
			return fmt.Errorf("%s not found in state", featureAvailabilityFlagDataNode)
		}
		flag, err := featureAvailabilityFlagAccGet(name, email)
		if err != nil {
			return fmt.Errorf("reading feature flag %q: %w", name, err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-feature-availability-flag",
			fmt.Sprintf("%s/_apis/FeatureFlags/%s?api-version=7.1-preview.1", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), name), flag)
		want := map[string]string{
			"id":              name,
			"name":            name,
			"explicit_state":  featureAvailabilityFlagAccDeref(flag.ExplicitState),
			"effective_state": featureAvailabilityFlagAccDeref(flag.EffectiveState),
			"description":     featureAvailabilityFlagAccDeref(flag.Description),
		}
		for attr, v := range want {
			if got := rs.Primary.Attributes[attr]; got != v {
				return fmt.Errorf("%s: state has %q, the service returned %q", attr, got, v)
			}
		}
		if want["effective_state"] != "On" && want["effective_state"] != "Off" {
			return fmt.Errorf("effective_state %q is neither On nor Off", want["effective_state"])
		}
		return nil
	}
}

func featureAvailabilityFlagAccDeref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// TestAccFeatureAvailabilityFlagDataSource_basic reads a service flag by name.
func TestAccFeatureAvailabilityFlagDataSource_basic(t *testing.T) {
	name := featureAvailabilityFlagAccName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureAvailabilityFlagData(name, ""),
				Check:  featureAvailabilityFlagDataChecks(name, ""),
			},
			{
				Config:             hclFeatureAvailabilityFlagData(name, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeatureAvailabilityFlagDataSource_forUser reads a service flag for the
// identity the tests run as, once by user id and once by e-mail address.
func TestAccFeatureAvailabilityFlagDataSource_forUser(t *testing.T) {
	testutils.PreCheck(t, nil)
	name := featureAvailabilityFlagAccName()
	userID, userEmail := featureAvailabilityFlagAccIdentity(t)
	if userEmail == "" {
		t.Skip("the e-mail address of the identity the tests run as is not available")
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureAvailabilityFlagData(name, fmt.Sprintf("user_id = %q", userID)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureAvailabilityFlagDataNode, "user_id", userID),
					featureAvailabilityFlagDataChecks(name, userEmail),
				),
			},
			{
				Config: hclFeatureAvailabilityFlagData(name, fmt.Sprintf("user_email = %q", userEmail)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureAvailabilityFlagDataNode, "user_email", userEmail),
					featureAvailabilityFlagDataChecks(name, userEmail),
				),
			},
			{
				Config:             hclFeatureAvailabilityFlagData(name, fmt.Sprintf("user_email = %q", userEmail)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
