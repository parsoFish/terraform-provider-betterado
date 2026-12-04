//go:build (all || data_feature_availability_flags) && !exclude_data_feature_availability_flags

package acceptancetests

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	featureAvailabilityFlagsListNode = "data.betterado_feature_availability_flags.test"
	// Listing needs the View All Feature Flags permission, which a plain token
	// lacks (the service answers 403): the tests run only when the operator
	// states that the token has it.
	featureAvailabilityFlagsListOptInEnv = "AZDO_TEST_FEATURE_FLAGS_LIST"
	// An e-mail address of a user of the organization, for the per-user listing.
	featureAvailabilityFlagsListUserEmailEnv = "AZDO_TEST_FEATURE_FLAGS_USER_EMAIL"
)

func featureAvailabilityFlagsListRequireOptIn(t *testing.T) {
	t.Helper()
	if os.Getenv(featureAvailabilityFlagsListOptInEnv) == "" {
		t.Skipf("%s not set: listing feature flags needs the View All Feature Flags permission", featureAvailabilityFlagsListOptInEnv)
	}
}

func hclFeatureAvailabilityFlagsList(email string) string {
	if email == "" {
		return `data "betterado_feature_availability_flags" "test" {}`
	}
	return fmt.Sprintf(`
data "betterado_feature_availability_flags" "test" {
  user_email = %q
}
`, email)
}

func featureAvailabilityFlagsListDeref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// checkFeatureAvailabilityFlagsListMatchesAPI compares the listed flags with the API, in name order.
func checkFeatureAvailabilityFlagsListMatchesAPI(email string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[strings.TrimPrefix(featureAvailabilityFlagsListNode, "data.")]
		if !ok {
			return fmt.Errorf("data source %s not found in state", featureAvailabilityFlagsListNode)
		}
		attrs := res.Primary.Attributes

		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		args := featureavailabilityapi.GetAllFeatureFlagsArgs{}
		if email != "" {
			args.UserEmail = converter.String(email)
		}
		flags, err := clients.FeatureAvailabilityClient.GetAllFeatureFlags(clients.Ctx, args)
		if err != nil {
			return fmt.Errorf("GetAllFeatureFlags: %w", err)
		}
		api := *flags
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-feature-availability-flags",
			fmt.Sprintf("%s/_apis/FeatureFlags?api-version=7.1-preview.1", orgURL), api)

		sort.SliceStable(api, func(i, j int) bool {
			return featureAvailabilityFlagsListDeref(api[i].Name) < featureAvailabilityFlagsListDeref(api[j].Name)
		})
		if len(api) == 0 {
			return fmt.Errorf("the API listed no feature flags: the test proves nothing")
		}
		if got := attrs["flags.#"]; got != strconv.Itoa(len(api)) {
			return fmt.Errorf("flags.#: state %s, API %d", got, len(api))
		}
		for i, want := range api {
			prefix := fmt.Sprintf("flags.%d.", i)
			for key, value := range map[string]string{
				"name":            featureAvailabilityFlagsListDeref(want.Name),
				"description":     featureAvailabilityFlagsListDeref(want.Description),
				"effective_state": featureAvailabilityFlagsListDeref(want.EffectiveState),
				"explicit_state":  featureAvailabilityFlagsListDeref(want.ExplicitState),
			} {
				if attrs[prefix+key] != value {
					return fmt.Errorf("%s%s: state %q, API %q", prefix, key, attrs[prefix+key], value)
				}
			}
		}
		return nil
	}
}

// TestAccFeatureAvailabilityFlagsDataSource_basic lists the service feature
// flags for the organization and compares them with the API.
func TestAccFeatureAvailabilityFlagsDataSource_basic(t *testing.T) {
	featureAvailabilityFlagsListRequireOptIn(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureAvailabilityFlagsList(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureAvailabilityFlagsListNode, "id", "all"),
					resource.TestCheckResourceAttrSet(featureAvailabilityFlagsListNode, "flags.0.name"),
					resource.TestCheckResourceAttrSet(featureAvailabilityFlagsListNode, "flags.0.effective_state"),
					checkFeatureAvailabilityFlagsListMatchesAPI(""),
				),
			},
			{
				Config:             hclFeatureAvailabilityFlagsList(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccFeatureAvailabilityFlagsDataSource_userEmail lists the flags as one user sees them.
func TestAccFeatureAvailabilityFlagsDataSource_userEmail(t *testing.T) {
	featureAvailabilityFlagsListRequireOptIn(t)
	email := os.Getenv(featureAvailabilityFlagsListUserEmailEnv)
	if email == "" {
		t.Skipf("%s not set: a user e-mail address of the organization is needed", featureAvailabilityFlagsListUserEmailEnv)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclFeatureAvailabilityFlagsList(email),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(featureAvailabilityFlagsListNode, "id", email),
					resource.TestCheckResourceAttr(featureAvailabilityFlagsListNode, "user_email", email),
					checkFeatureAvailabilityFlagsListMatchesAPI(email),
				),
			},
			{
				Config:             hclFeatureAvailabilityFlagsList(email),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}
